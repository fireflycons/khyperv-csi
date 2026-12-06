//go:build linux

package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"strconv"
	"syscall"

	"github.com/sirupsen/logrus"
	"github.com/spf13/cobra"

	"github.com/fireflycons/hypervcsi/cmd/shared"
	"github.com/fireflycons/hypervcsi/internal/linux/driver"
	"github.com/fireflycons/hypervcsi/internal/linux/kvp"
)

var (
	endpointFlag               string
	urlFlag                    string
	driverNameFlag             string
	debugAddrFlag              string
	apiKeyFlag                 string
	logLevelFlag               uint32
	volumeLimitFlag            uint
	defaultVolumesPageSizeFlag uint
	validateAttachmentFlag     bool
)

var rootCmd = &cobra.Command{
	Use:   "hyperv-csi-plugin",
	Short: "Kubernetes CSI driver for Hyper-V VHDX volumes",
	Long: `
Runs the CSI driver for persistent volumes backed by Hyper-V VHDX disks.

It always serves the CSI node service, which formats and mounts the disks attached
to this VM. When an API key is given (--api-key or API_KEY) it also serves the
controller service, which creates, attaches and resizes disks through the
khypervprovider Windows service at --url.`,
	RunE:         runDriver,
	SilenceUsage: true,
}

// Execute adds all child commands to the root command and sets flags appropriately.
// This is called by main.main(). It only needs to happen once to the rootCmd.
func Execute() {
	err := rootCmd.Execute()
	if err != nil {
		os.Exit(1)
	}
}

func init() {
	rootCmd.Flags().StringVarP(&endpointFlag, "endpoint", "e", envOrDefaultString("ENDPOINT", "unix:///var/lib/kubelet/plugins/"+driver.DefaultDriverName+"/csi.sock"), "CSI endpoint")
	rootCmd.Flags().StringVarP(&urlFlag, "url", "u", os.Getenv("URL"), "URL of khypervprovider Windows Service")
	rootCmd.Flags().StringVarP(&driverNameFlag, "driver-name", "n", driver.DefaultDriverName, "Name for the driver")
	rootCmd.Flags().StringVarP(&debugAddrFlag, "debug-addr", "d", "", "Address to serve the HTTP debug server on")
	rootCmd.Flags().StringVarP(&apiKeyFlag, "api-key", "k", os.Getenv("API_KEY"), "API key to access Hyper-V service backend")
	rootCmd.Flags().Uint32VarP(&logLevelFlag, "log-level", "v", envOrDefaultUint32("LOG_LEVEL", uint32(logrus.InfoLevel)), "Log level (higher = more verbose)")
	rootCmd.Flags().UintVar(&volumeLimitFlag, "volume-limit", envOrDefaultUint("VOLUME_LIMIT", 0), "Maximum number of volumes that can be attached to this node. 0 leaves it to Kubernetes. (env VOLUME_LIMIT)")
	rootCmd.Flags().UintVar(&defaultVolumesPageSizeFlag, "default-volumes-page-size", envOrDefaultUint("DEFAULT_VOLUMES_PAGE_SIZE", 0), "Page size for ListVolumes when the caller does not set one. 0 means the driver default of 50. (env DEFAULT_VOLUMES_PAGE_SIZE)")
	rootCmd.Flags().BoolVar(&validateAttachmentFlag, "validate-attachment", envOrDefaultBool("VALIDATE_ATTACHMENT", false), "Check that the device is in the running state before staging a volume. (env VALIDATE_ATTACHMENT)")

	shared.InitDocCmd(rootCmd)
	shared.InitSysinfoCmd(rootCmd)
}

func envOrDefaultString(varname, defaultValue string) string {

	if v, present := os.LookupEnv(varname); present {
		return v
	}

	return defaultValue
}

//nolint:unparam // general-purpose helper; callers may pass any default
func envOrDefaultUint32(varname string, defaultValue uint32) uint32 {

	if v, present := os.LookupEnv(varname); present {
		i, err := strconv.ParseUint(v, 10, 32)

		if err != nil {
			return defaultValue
		}

		return uint32(i)
	}

	return defaultValue
}

//nolint:unparam // general-purpose helper; callers may pass any default
func envOrDefaultUint(varname string, defaultValue uint) uint {

	if v, present := os.LookupEnv(varname); present {
		i, err := strconv.ParseUint(v, 10, strconv.IntSize)

		if err != nil {
			return defaultValue
		}

		return uint(i)
	}

	return defaultValue
}

func envOrDefaultBool(varname string, defaultValue bool) bool {

	if v, present := os.LookupEnv(varname); present {
		b, err := strconv.ParseBool(v)

		if err != nil {
			return defaultValue
		}

		return b
	}

	return defaultValue
}

// runDriver runs the driver until it is stopped by a signal. An error is returned,
// and the process exits non-zero, if the driver cannot be created or fails.
func runDriver(*cobra.Command, []string) error {

	drv, err := driver.NewDriver(
		&driver.NewDriverParams{
			Endpoint:   endpointFlag,
			URL:        urlFlag,
			DriverName: driverNameFlag,
			DebugAddr:  debugAddrFlag,
			Metadata:   kvp.New(),
			ApiKey:     apiKeyFlag,

			DefaultVolumesPageSize: defaultVolumesPageSizeFlag,
			ValidateAttachment:     validateAttachmentFlag,
			VolumeLimit:            volumeLimitFlag,
			LogLevel: func() logrus.Level {
				if logLevelFlag > uint32(logrus.TraceLevel) {
					return logrus.TraceLevel
				}
				return logrus.Level(logLevelFlag)
			}(),
		},
	)

	if err != nil {
		return err
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	c := make(chan os.Signal, 1)
	signal.Notify(c, os.Interrupt, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-c
		cancel()
	}()

	if err := drv.Run(ctx); err != nil {
		return fmt.Errorf("driver failed: %w", err)
	}

	return nil
}
