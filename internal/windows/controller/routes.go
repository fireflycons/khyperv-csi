//go:build windows

package controller

import (
	"errors"
	"fmt"
	"math"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"google.golang.org/grpc/codes"

	"github.com/fireflycons/hypervcsi/internal/models/rest"
	"github.com/fireflycons/hypervcsi/internal/windows/vhd"
)

// RegisterRoutes registers the API's handlers on router. The service and the
// contract tests both use it, so the tests check the routes the service serves.
func RegisterRoutes(router gin.IRoutes, s ControllerServer) {
	router.GET("/volume/:name", s.HandleGetVolume)
	router.POST("/volume/:name/size/:size", s.HandleCreateVolume)
	router.DELETE("/volume/:id", s.HandleDeleteVolume)
	router.PUT("/volume/:id/size/:size", s.HandleExpandVolume)
	router.GET("/volumes", s.HandleListVolumes)
	router.GET("/capacity", s.HandleGetCapacity)
	router.PUT("/attachment/:nodeid/volume/:volid", s.HandlePublishVolume)
	router.DELETE("/attachment/:nodeid/volume/:volid", s.HandleUnpublishVolume)
	router.GET("/healthz", s.HandleHealthCheck)
	router.GET("/vms", s.HandleListVMs)
	router.GET("/vm", s.HandleGetVM)
	router.POST("/snapshot/:name/volume/:volid", s.HandleCreateSnapshot)
	router.DELETE("/snapshot/:id", s.HandleDeleteSnapshot)
	router.GET("/snapshots", s.HandleListSnapshots)
}

// @BasePath		/
// @Summary		Create a new VHD
// @Param			X-Api-Key			header	string	true	"API Key"
// @Param			size				path	int		true	"Volume size"
// @Param			name				path	string	true	"Volume name"
// @Param			vhdType				query	string	false	"dynamic (the default) or fixed. A fixed VHDX is made in the background, and can't be expanded."
// @Param			blockSize			query	int		false	"Block size in bytes: a power of two from 1MiB to 256MiB. Dynamic only."
// @Param			logicalSectorSize	query	int		false	"Logical sector size in bytes: 512 or 4096"
// @Param			physicalSectorSize	query	int		false	"Physical sector size in bytes: 512 or 4096"
// @Param			sourceSnapshotId	query	string	false	"Restore this snapshot into the volume. Not with sourceVolumeId or the options."
// @Param			sourceVolumeId		query	string	false	"Clone this volume. Not with sourceSnapshotId or the options."
// @Schemes		http
// @Description	Create a new VHD. A volume with a source is copied, and a fixed volume is made, in the background: until it is done, the call returns code ABORTED, and is to be made again.
// @Tags			Disks
// @Accept			json
// @Produce		json
// @Success		201	{object}	rest.GetVolumeResponse
// @Failure		400	{object}	rest.Error	"Invalid arguments"
// @Failure		403	{object}	rest.Error	"Access denied"
// @Failure		404	{object}	rest.Error	"Source not found"
// @Failure		409	{object}	rest.Error
// @Failure		500	{object}	rest.Error	"Copy or fixed disk in progress (code ABORTED), or other errors"
// @Router			/volume/{name}/size/{size} [post]
func (s *controllerServer) HandleCreateVolume(ctx *gin.Context) {

	name := ctx.Param("name")

	if !requireName(ctx, name, "volume name") {
		return
	}

	size := ctx.Param("size")

	if size == "" {
		abortInvalidArgument(ctx, "missing volume size")
		return
	}

	sizeBytes, err := strconv.ParseInt(size, 10, 64)

	if err != nil {
		abortArgumentError(ctx, fmt.Errorf("invalid volume size: %w", err))
		return
	}

	if sizeBytes < 0 {
		abortInvalidArgument(ctx, "volume size cannot be negative")
		return
	}

	options, source, err := rest.ParseCreateVolumeQuery(ctx.Request.URL.Query())

	if err != nil {
		abortArgumentError(ctx, err)
		return
	}

	resp, err := s.CreateVolume(name, sizeBytes, options, source)
	processResponse(ctx, resp, http.StatusCreated, err)
}

// @BasePath		/
// @Summary		Get an existing VHD
// @Param			X-Api-Key	header	string	true	"API Key"
// @Param			name		path	string	true	"Volume name or ID"
// @Schemes		http
// @Description	Get an existing VHD
// @Tags			Disks
// @Accept			json
// @Produce		json
// @Success		200	{object}	rest.GetVolumeResponse
// @Failure		400	{object}	rest.Error	"Invalid arguments"
// @Failure		403	{object}	rest.Error	"Access denied"
// @Failure		404	{object}	rest.Error	"Not found"
// @Failure		409	{object}	rest.Error
// @Failure		500	{object}	rest.Error
// @Router			/volume/{name} [get]
func (s *controllerServer) HandleGetVolume(ctx *gin.Context) {

	name := ctx.Param("name")

	// A volume ID is a UUID, which is also a valid name.
	if !requireName(ctx, name, "volume name or ID") {
		return
	}

	resp, err := s.GetVolume(name)
	processResponse(ctx, resp, http.StatusOK, err)
}

// @BasePath		/
// @Summary		Delete a VHD
// @Param			X-Api-Key	header	string	true	"API Key"
// @Param			id			path	string	true	"Volume ID"
// @Schemes		http
// @Description	Delete a VHD
// @Tags			Disks
// @Accept			json
// @Produce		json
// @Success		204
// @Failure		400	{object}	rest.Error	"Invalid arguments"
// @Failure		403	{object}	rest.Error	"Access denied"
// @Failure		500	{object}	rest.Error
// @Router			/volume/{id} [delete]
func (s *controllerServer) HandleDeleteVolume(ctx *gin.Context) {

	volId := ctx.Param("id")

	if !requireUUID(ctx, volId, "volume ID") {
		return
	}

	err := s.DeleteVolume(volId)
	processResponse(ctx, nil, http.StatusNoContent, err)
}

// @BasePath		/
// @Summary		List volumes
// @Param			X-Api-Key	header	string	true	"API Key"
// @Param			maxentries	query	int		false	"Maximum entires to return"
// @Param			nexttoken	query	string	false	"Next token for pagination"
// @Schemes		http
// @Description	List volumes
// @Tags			Disks
// @Accept			json
// @Produce		json
// @Success		200	{object}	rest.ListVolumesResponse
// @Failure		400	{object}	rest.Error	"Invalid arguments"
// @Failure		403	{object}	rest.Error	"Access denied"
// @Failure		500	{object}	rest.Error
// @Router			/volumes [get]
func (s *controllerServer) HandleListVolumes(ctx *gin.Context) {

	maxEntries := func() int {
		v := ctx.Query("maxentries")
		if v == "" {
			return 0
		}

		if m, err := strconv.Atoi(v); err != nil {
			ctx.JSON(http.StatusBadRequest, rest.Error{
				Code:    codes.InvalidArgument,
				Message: fmt.Errorf("invalid maxentries: %w", err).Error(),
			})
			return -1
		} else {
			return m
		}
	}()

	if maxEntries == -1 {
		return
	}

	me := func() int32 {
		v := maxEntries
		if v < 0 {
			v = -v
		}
		if v > math.MaxInt32 {
			return math.MaxInt32
		}

		//nolint:gosec // conversion is safe
		return int32(v)
	}()

	resp, err := s.ListVolumes(me, ctx.Query("nexttoken"))
	processResponse(ctx, resp, http.StatusOK, err)
}

// @BasePath		/
// @Summary		Get storage capacity
// @Param			X-Api-Key	header	string	true	"API Key"
// @Schemes		http
// @Description	Returns available capacity for new volumes, accounting for dynamic disk sizing
// @Tags			Disks
// @Accept			json
// @Produce		json
// @Success		200	{object}	rest.GetCapacityResponse
// @Failure		403	{object}	rest.Error	"Access denied"
// @Failure		500	{object}	rest.Error
// @Router			/capacity [get]
func (s *controllerServer) HandleGetCapacity(ctx *gin.Context) {

	resp, err := s.GetCapacity()
	processResponse(ctx, resp, http.StatusOK, err)
}

// @BasePath		/
// @Summary		Publish Volume
// @Param			X-Api-Key	header	string	true	"API Key"
// @Schemes		http
// @Param			nodeid	path	string	true	"Node ID"
// @Param			volid	path	string	true	"Volume ID"
// @Description	Attaches a volume to a node
// @Tags			Disks
// @Accept			json
// @Produce		json
// @Success		204
// @Failure		400	{object}	rest.Error	"Invalid arguments"
// @Failure		403	{object}	rest.Error	"Access denied"
// @Failure		500	{object}	rest.Error
// @Router			/attachment/{nodeid}/volume/{volid} [put]
func (s *controllerServer) HandlePublishVolume(ctx *gin.Context) {

	volId, nodeId := ctx.Param("volid"), ctx.Param("nodeid")

	if !requireUUID(ctx, nodeId, "node ID") || !requireUUID(ctx, volId, "volume ID") {
		return
	}

	err := s.PublishVolume(volId, nodeId)
	processResponse(ctx, nil, http.StatusNoContent, err)
}

// @BasePath		/
// @Summary		Unpublish Volume
// @Param			X-Api-Key	header	string	true	"API Key"
// @Schemes		http
// @Param			nodeid	path	string	true	"Node ID"
// @Param			volid	path	string	true	"Volume ID"
// @Description	Detaches a volume from a node
// @Tags			Disks
// @Accept			json
// @Produce		json
// @Success		204
// @Failure		400	{object}	rest.Error	"Invalid arguments"
// @Failure		403	{object}	rest.Error	"Access denied"
// @Failure		500	{object}	rest.Error
// @Router			/attachment/{nodeid}/volume/{volid} [delete]
func (s *controllerServer) HandleUnpublishVolume(ctx *gin.Context) {

	volId, nodeId := ctx.Param("volid"), ctx.Param("nodeid")

	if !requireUUID(ctx, nodeId, "node ID") || !requireUUID(ctx, volId, "volume ID") {
		return
	}

	err := s.UnpublishVolume(volId, nodeId)
	processResponse(ctx, nil, http.StatusNoContent, err)
}

// @BasePath		/
// @Summary		Expand a VHD
// @Param			X-Api-Key	header	string	true	"API Key"
// @Param			size		path	int		true	"Volume size"
// @Param			id			path	string	true	"Volume id"
// @Schemes		http
// @Description	Expand a VHD. A fixed VHDX can't be expanded.
// @Tags			Disks
// @Accept			json
// @Produce		json
// @Success		200	{object}	rest.ExpandVolumeResponse
// @Failure		400	{object}	rest.Error	"Invalid arguments"
// @Failure		403	{object}	rest.Error	"Access denied"
// @Failure		404	{object}	rest.Error	"Not found"
// @Failure		409	{object}	rest.Error
// @Failure		412	{object}	rest.Error	"The VHDX is fixed"
// @Failure		500	{object}	rest.Error
// @Router			/volume/{id}/size/{size} [put]
func (s *controllerServer) HandleExpandVolume(ctx *gin.Context) {

	id := ctx.Param("id")

	if !requireUUID(ctx, id, "volume ID") {
		return
	}

	size := ctx.Param("size")

	if size == "" {
		abortInvalidArgument(ctx, "missing volume size")
		return
	}

	sizeBytes, err := strconv.ParseInt(size, 10, 64)

	if err != nil {
		abortArgumentError(ctx, fmt.Errorf("invalid volume size: %w", err))
		return
	}

	if sizeBytes < 0 {
		abortInvalidArgument(ctx, "volume size cannot be negative")
		return
	}

	resp, err := s.ExpandVolume(id, sizeBytes)
	processResponse(ctx, resp, http.StatusOK, err)
}

// @BasePath		/
// @Summary		Check Health
// @Schemes		http
// @Description	Checks the health of the service
// @Tags			Probe
// @Accept			json
// @Produce		json
// @Success		200	{object}	rest.HealthyResponse
// @Failure		500	{object}	rest.Error
// @Router			/healthz [get]
func (s *controllerServer) HandleHealthCheck(ctx *gin.Context) {
	v := s.runner.Version()

	if v.Major < 0 {
		ctx.JSON(http.StatusInternalServerError, rest.Error{
			Code:    codes.Internal,
			Message: "Hyper-V backend unhealthy. Refer to eventlog on Hyper-V server",
		})
		return
	}

	ctx.JSON(http.StatusOK, rest.HealthyResponse{
		Status: "ok",
	})
}

// @BasePath		/
// @Summary		List Virtual Machines
// @Schemes		http
// @Param			X-Api-Key	header	string	true	"API Key"
// @Description	Lists all VMs on the Hyper-V server
// @Tags			Virtual Machines
// @Accept			json
// @Produce		json
// @Success		200	{object}	rest.ListVMResponse
// @Failure		500	{object}	rest.Error
// @Router			/vms [get]
func (s *controllerServer) HandleListVMs(ctx *gin.Context) {

	vms, err := s.ListVms()
	processResponse(ctx, vms, http.StatusOK, err)
}

// @BasePath		/
// @Summary		Get Virtual Machine
// @Schemes		http
// @Param			X-Api-Key	header	string	true	"API Key"
// @Param			nodeid		path	string	true	"Node ID"
// @Description	Gets a VM by node ID
// @Tags			Virtual Machines
// @Accept			json
// @Produce		json
// @Success		200	{object}	rest.GetVMResponse
// @Failure		400	{object}	rest.Error	"Invalid arguments"
// @Failure		500	{object}	rest.Error
// @Router			/vm [get]
func (s *controllerServer) HandleGetVM(ctx *gin.Context) {

	nodeId := ctx.Query("id")

	if !requireUUID(ctx, nodeId, "node ID") {
		return
	}

	vm, err := s.GetVm(nodeId)
	processResponse(ctx, vm, http.StatusOK, err)
}

// @BasePath		/
// @Summary		Create a snapshot
// @Param			X-Api-Key	header	string	true	"API Key"
// @Param			name		path	string	true	"Snapshot name"
// @Param			volid		path	string	true	"Source volume ID"
// @Schemes		http
// @Description	Starts a snapshot of a volume, or reports on the snapshot with that name. The copy runs in the background: readyToUse is false until it is done.
// @Tags			Snapshots
// @Accept			json
// @Produce		json
// @Success		201	{object}	rest.GetSnapshotResponse
// @Failure		400	{object}	rest.Error	"Invalid arguments"
// @Failure		403	{object}	rest.Error	"Access denied"
// @Failure		404	{object}	rest.Error	"Source volume not found"
// @Failure		409	{object}	rest.Error	"Snapshot exists with a different source volume"
// @Failure		500	{object}	rest.Error
// @Router			/snapshot/{name}/volume/{volid} [post]
func (s *controllerServer) HandleCreateSnapshot(ctx *gin.Context) {

	name, volId := ctx.Param("name"), ctx.Param("volid")

	if !requireName(ctx, name, "snapshot name") || !requireUUID(ctx, volId, "volume ID") {
		return
	}

	resp, err := s.CreateSnapshot(name, volId)
	processResponse(ctx, resp, http.StatusCreated, err)
}

// @BasePath		/
// @Summary		Delete a snapshot
// @Param			X-Api-Key	header	string	true	"API Key"
// @Param			id			path	string	true	"Snapshot ID"
// @Schemes		http
// @Description	Deletes a snapshot, stopping its copy if it is running
// @Tags			Snapshots
// @Accept			json
// @Produce		json
// @Success		204
// @Failure		400	{object}	rest.Error	"Invalid arguments"
// @Failure		403	{object}	rest.Error	"Access denied"
// @Failure		500	{object}	rest.Error
// @Router			/snapshot/{id} [delete]
func (s *controllerServer) HandleDeleteSnapshot(ctx *gin.Context) {

	id := ctx.Param("id")

	if !requireUUID(ctx, id, "snapshot ID") {
		return
	}

	err := s.DeleteSnapshot(id)
	processResponse(ctx, nil, http.StatusNoContent, err)
}

// @BasePath		/
// @Summary		List snapshots
// @Param			X-Api-Key		header	string	true	"API Key"
// @Param			maxentries		query	int		false	"Maximum entries to return"
// @Param			nexttoken		query	string	false	"Next token for pagination"
// @Param			sourcevolumeid	query	string	false	"Only snapshots of this volume"
// @Param			snapshotid		query	string	false	"Only the snapshot with this ID"
// @Schemes		http
// @Description	Lists snapshots, finished and being copied, sorted by ID
// @Tags			Snapshots
// @Accept			json
// @Produce		json
// @Success		200	{object}	rest.ListSnapshotsResponse
// @Failure		400	{object}	rest.Error	"Invalid arguments"
// @Failure		403	{object}	rest.Error	"Access denied"
// @Failure		500	{object}	rest.Error	"Invalid token (code ABORTED), or other errors"
// @Router			/snapshots [get]
func (s *controllerServer) HandleListSnapshots(ctx *gin.Context) {

	maxEntries := int64(0)

	if v := ctx.Query("maxentries"); v != "" {
		var err error

		if maxEntries, err = strconv.ParseInt(v, 10, 32); err != nil || maxEntries < 0 {
			abortInvalidArgument(ctx, fmt.Sprintf("invalid maxentries %q", v))
			return
		}
	}

	sourceVolumeID, snapshotID := ctx.Query("sourcevolumeid"), ctx.Query("snapshotid")

	if sourceVolumeID != "" && !requireUUID(ctx, sourceVolumeID, "source volume ID") {
		return
	}

	if snapshotID != "" && !requireUUID(ctx, snapshotID, "snapshot ID") {
		return
	}

	resp, err := s.ListSnapshots(int32(maxEntries), ctx.Query("nexttoken"), sourceVolumeID, snapshotID)
	processResponse(ctx, resp, http.StatusOK, err)
}

func processResponse(ctx *gin.Context, response any, okStatus int, err error) {

	if err != nil {
		ctx.JSON(errorToHttpStatus(err), err)
		return
	}

	if response != nil {
		ctx.JSON(okStatus, response)
	} else {
		ctx.Status(okStatus)
	}
}

// requireName checks that value is a valid volume name. If not, it writes a
// 400 response and returns false.
func requireName(ctx *gin.Context, value, what string) bool {
	if value == "" {
		abortInvalidArgument(ctx, "missing "+what)
		return false
	}

	if !vhd.IsValidName(value) {
		abortInvalidArgument(ctx, fmt.Sprintf("invalid %s %q: only letters, digits, '.', '_' and '-' are allowed", what, value))
		return false
	}

	return true
}

// requireUUID checks that value is a UUID. If not, it writes a 400 response
// and returns false.
func requireUUID(ctx *gin.Context, value, what string) bool {
	if value == "" {
		abortInvalidArgument(ctx, "missing "+what)
		return false
	}

	if _, err := uuid.Parse(value); err != nil {
		abortInvalidArgument(ctx, fmt.Sprintf("invalid %s %q: must be a UUID", what, value))
		return false
	}

	return true
}

func abortInvalidArgument(ctx *gin.Context, message string) {
	ctx.JSON(http.StatusBadRequest, &rest.Error{
		Code:    codes.InvalidArgument,
		Message: message,
	})
}

func abortArgumentError(ctx *gin.Context, err error) {
	ctx.JSON(http.StatusBadRequest, &rest.Error{
		Code:    codes.InvalidArgument,
		Message: err.Error(),
	})
}

// Map gRPC codes to appropriate HTTP status
var codeLookup = map[codes.Code]int{
	codes.OK:                 200,
	codes.Canceled:           500,
	codes.Unknown:            500,
	codes.InvalidArgument:    400,
	codes.DeadlineExceeded:   504,
	codes.NotFound:           404,
	codes.AlreadyExists:      409,
	codes.PermissionDenied:   403,
	codes.ResourceExhausted:  500,
	codes.FailedPrecondition: 412,
	codes.Aborted:            500,
	codes.OutOfRange:         400,
	codes.Unimplemented:      501,
	codes.Internal:           500,
	codes.Unavailable:        503,
	codes.DataLoss:           500,
	codes.Unauthenticated:    401,
}

func errorToHttpStatus(err error) int {

	restErr := &rest.Error{}

	if !errors.As(err, &restErr) {
		return http.StatusInternalServerError
	}

	if code, ok := codeLookup[restErr.Code]; ok {
		return code
	}

	return http.StatusInternalServerError
}
