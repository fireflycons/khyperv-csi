//go:build windows

package controller

import (
	"context"
	"errors"
	"io"
	"slices"
	"sync"

	"github.com/gin-gonic/gin"
	"github.com/sirupsen/logrus"
	"google.golang.org/grpc/codes"

	"github.com/fireflycons/hypervcsi/internal/constants"
	"github.com/fireflycons/hypervcsi/internal/filecopy"
	"github.com/fireflycons/hypervcsi/internal/models/rest"
	"github.com/fireflycons/hypervcsi/internal/windows/messages"
	"github.com/fireflycons/hypervcsi/internal/windows/powershell"
	"github.com/fireflycons/hypervcsi/internal/windows/vhd"
)

// ControllerServer implements the backend in Hyper-V land
// to the ControllerServer running in-cluster
type ControllerServer interface {

	/*
		API methods
	*/
	CreateVolume(name string, size int64, options rest.VolumeOptions, source rest.VolumeSource) (*rest.GetVolumeResponse, error)
	DeleteVolume(volId string) error
	GetCapacity() (*rest.GetCapacityResponse, error)
	ListVolumes(maxEntries int32, nextToken string) (*rest.ListVolumesResponse, error)
	GetVolume(name string) (*rest.GetVolumeResponse, error)
	ListVms() (*rest.ListVMResponse, error)
	GetVm(nodeID string) (*rest.GetVMResponse, error)
	PublishVolume(volumeId, nodeId string) error
	UnpublishVolume(volumeId, nodeId string) error
	ExpandVolume(volumeId string, size int64) (*rest.ExpandVolumeResponse, error)
	CreateSnapshot(name, sourceVolumeID string) (*rest.GetSnapshotResponse, error)
	DeleteSnapshot(id string) error
	ListSnapshots(maxEntries int32, nextToken, sourceVolumeID, snapshotID string) (*rest.ListSnapshotsResponse, error)

	/*
		GIN routes
	*/
	HandleCreateVolume(*gin.Context)
	HandleGetVolume(*gin.Context)
	HandleDeleteVolume(*gin.Context)
	HandleListVolumes(*gin.Context)
	HandleGetCapacity(*gin.Context)
	HandlePublishVolume(*gin.Context)
	HandleUnpublishVolume(*gin.Context)
	HandleExpandVolume(*gin.Context)
	HandleHealthCheck(*gin.Context)
	HandleListVMs(*gin.Context)
	HandleGetVM(*gin.Context)
	HandleCreateSnapshot(*gin.Context)
	HandleDeleteSnapshot(*gin.Context)
	HandleListSnapshots(*gin.Context)

	Logger() *logrus.Logger
	Close()
}

var _ ControllerServer = (*controllerServer)(nil)

type controllerServer struct {

	// Path to directory containing VHDs
	PVStore string

	// If this is non-nil then there was an error intitializing
	// the PV storage. All calls to the interface should return an error
	Err error

	runner powershell.Runner

	// shadowRunner runs only the shadow copy calls, which take seconds, so
	// that they don't hold up the calls on runner.
	shadowRunner powershell.Runner

	// copies runs the file copies for snapshots.
	copies *filecopy.Manager

	// openFile opens the source of a copy. Tests replace it.
	openFile func(path string) (io.ReadCloser, error)

	// newFixedDisk makes a fixed VHDX in the background. Tests replace it.
	newFixedDisk func(ctx context.Context, path string, size int64, options rest.VolumeOptions) error

	// copyMu serializes the snapshot calls and the creation of volumes that
	// are copies or fixed, and guards snapshotJobs and volumeJobs.
	copyMu sync.Mutex

	// snapshotJobs holds, by name, the snapshots this process started copying
	// and has not yet seen finish.
	snapshotJobs map[string]*snapshotJob

	// volumeJobs holds, by name, the job IDs of volumes this process started
	// restoring, cloning or making fixed, and has not yet seen finish.
	volumeJobs map[string]string

	log *logrus.Logger
}

// NewController creates a new instance of the controller server
func NewController(logger *logrus.Logger, pvstore string) (*controllerServer, error) {

	runner, err := powershell.NewRunner(powershell.WithModules(constants.PowerShellModule))

	if err != nil {
		return nil, err
	}

	if pvstore == "" {
		// No user supplied store - let system choose.
		//nolint:govet // intentional redeclaration of err
		var err error
		pvstore, err = vhd.GetStorePath(runner)

		if err != nil {
			return nil, err
		}
	}

	shadowRunner, err := powershell.NewRunner(powershell.WithModules(constants.PowerShellModule))

	if err != nil {
		runner.Exit()
		return nil, err
	}

	logger.WithField("store", pvstore).Info("Selected PV store directory")
	s := &controllerServer{
		PVStore:      pvstore,
		log:          logger,
		runner:       runner,
		shadowRunner: shadowRunner,
		copies:       filecopy.NewManager(maxConcurrentCopies, logger.WithField("component", "filecopy")),
		openFile:     openFile,
		newFixedDisk: newFixedDisk,
		snapshotJobs: map[string]*snapshotJob{},
		volumeJobs:   map[string]string{},
	}

	// No copy can be running yet, so every partial copy and marked shadow is
	// left over.
	s.removeLeftoverCopies()

	if removed, err := vhd.RemoveOrphanShadows(shadowRunner, s.shadowMarkers()); err != nil {
		logger.WithError(err).Warn(messages.CONTROLLER_ORPHAN_SHADOWS_FAILED)
	} else if len(removed) > 0 {
		logger.WithField("shadow_ids", removed).Info(messages.CONTROLLER_ORPHAN_SHADOWS)
	}

	return s, nil
}

// Close releases any resources associated with the controller server
func (s *controllerServer) Close() {

	// First, as the copies' cleanup removes shadows through shadowRunner
	if s.copies != nil {
		s.copies.Close()
	}

	if s.shadowRunner != nil {
		s.shadowRunner.Exit()
	}

	if s.runner != nil {
		s.runner.Exit()
	}
}

func (s *controllerServer) Logger() *logrus.Logger {
	return s.log
}

// Log any error and convert to rest.Error for returning to the kube controller
func (*controllerServer) processError(err error, logEntry *logrus.Entry, message string, dontLogCodes ...codes.Code) *rest.Error {

	restErr := &rest.Error{}

	if !errors.As(err, &restErr) {
		restErr = &rest.Error{
			Code:    codes.Internal,
			Message: err.Error(),
		}
	}

	if !slices.Contains(dontLogCodes, restErr.Code) {
		logEntry.WithField("error", err.Error()).Error(message)
	}

	return restErr
}
