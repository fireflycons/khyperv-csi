//go:build windows

package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
	"github.com/spf13/cobra"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"

	"github.com/fireflycons/hypervcsi/cmd/khypervprovider/psmodule"
	"github.com/fireflycons/hypervcsi/internal/constants"
	"github.com/fireflycons/hypervcsi/internal/logging/wineventlog"
	"github.com/fireflycons/hypervcsi/internal/windows/win32"
)

var (
	sslFlag                   bool
	certFlag                  string
	keyFlag                   string
	pvDirectoryFlag           string
	distinguishedNameCAFlag   string
	distinguishedNameCertFlag string
)

var installCmd = &cobra.Command{
	Use:   "install",
	Short: "Installs this application as a Windows service",
	Long: `
You can serve via HTTPS by either
* Generating self signed certs with --ssl and related flags
* Providing a pre-created cert with --cert and --key

If you generate them here, all the cert files will be stored in the same
directory as this EXE.

Use --directory to specify where the service will store VHD volumes it creates.
If you omit this flag, the service will locate the locally attached drive with
the most free storage and create directory "Kubernetes Persistent Volumes" at
its root.

`,

	Run: executeInstall,
}

func init() {

	installCmd.Flags().Uint32VarP(&portFlag, "port", "p", constants.DefaultServicePort, "Port service will listen on")
	installCmd.Flags().BoolVarP(&sslFlag, "ssl", "s", false, "Generate self-signed CA and server certificates to use with service")
	installCmd.Flags().StringVar(&distinguishedNameCAFlag, "ca-name", autoDistinguishedName("Example Root CA", "Example CA Org", countryCode), "Distinguished name in RFC4514 format for generated self-signed CA certificate.")
	installCmd.Flags().StringVar(&distinguishedNameCertFlag, "cert-name", autoDistinguishedName(serverFqdn, constants.ServiceName, countryCode), "Distinguished name in RFC4514 format for generated server certificate.")
	installCmd.Flags().StringVarP(&certFlag, "cert", "c", "", "Provided certificate to use for HTTPS serving")
	installCmd.Flags().StringVarP(&keyFlag, "key", "k", "", "Key associated with the provided certificate")
	installCmd.Flags().StringVarP(&pvDirectoryFlag, "directory", "d", "", "Directory to store PV disks in. Omit to have the service choose.")
	installCmd.Flags().Uint32Var(&logLevelFlag, "log-level", uint32(logrus.InfoLevel), logLevelUsage)

	installCmd.MarkFlagsRequiredTogether("cert", "key")
	installCmd.MarkFlagsMutuallyExclusive("ssl", "cert")
	installCmd.MarkFlagsMutuallyExclusive("cert", "cert-name")
	installCmd.MarkFlagsMutuallyExclusive("cert", "ca-name")

	rootCmd.AddCommand(installCmd)
}

func executeInstall(*cobra.Command, []string) {

	if err := doInstall(); err != nil {
		log.Fatalf("%v", err)
	}
}

func doInstall() error { //nolint:gocyclo // not worth splitting up

	serviceArgs := []string{}

	useSSL := sslFlag || certFlag != ""

	hostname, err := win32.GetHostname()
	if err != nil {
		return fmt.Errorf("cannot determine hostname of this comuter: %w", err)
	}

	if pvDirectoryFlag != "" {
		var pvDirectory string
		if pvDirectory, err = preparePVDirectory(pvDirectoryFlag); err != nil {
			return err
		}

		serviceArgs = append(
			serviceArgs, []string{
				"--directory",
				pvDirectory,
			}...)
	}

	assertElevatedPrivilege()

	//nolint:govet // intentional redeclaration of err
	if err := psmodule.InstallModule(); err != nil {
		return err
	}

	psmodule.InstallLog.Println("PowerShell module installed")

	exepath := mustGetExePath()

	serviceControlManager, err := mgr.Connect()

	if err != nil {
		return fmt.Errorf("cannot connect to service manager: %w", err)
	}

	defer func() {
		_ = serviceControlManager.Disconnect()
	}()

	//nolint:govet // intentional redeclaration of err
	if err := assertService(serviceControlManager, constants.HyperVServiceName); err != nil {
		return err
	}

	// Now do the SSL stuff, if requested.
	if useSSL {
		psmodule.InstallLog.Println("Create self-signed certs:")

		//nolint:govet // intentional redeclaration of err
		if err := setupCerts(filepath.Dir(exepath)); err != nil {
			return err
		}
	}

	psmodule.InstallLog.Println("Installing Windows service")

	//nolint:govet // intentional redeclaration of err
	if err := assertService(serviceControlManager, constants.ServiceName); err == nil {
		return fmt.Errorf("service %s already exists", constants.ServiceName)
	}

	// Generate a random API key. It goes in a file only SYSTEM and
	// Administrators can read, not on the service command line, which any
	// local user can see.
	apiKey := uuid.NewString()

	keyFile, err := apiKeyFilePath()
	if err != nil {
		return err
	}

	//nolint:govet // intentional redeclaration of err
	if err := writeApiKeyFile(keyFile, apiKey); err != nil {
		return err
	}

	psmodule.InstallLog.Printf("API key written to %s", keyFile)

	if portFlag != constants.DefaultServicePort {
		serviceArgs = append(
			serviceArgs,
			[]string{
				"--port",
				strconv.Itoa(int(portFlag)),
			}...,
		)
	}

	if logLevelFlag != uint32(logrus.InfoLevel) {
		serviceArgs = append(
			serviceArgs,
			[]string{
				"--log-level",
				strconv.Itoa(int(logLevelFlag)),
			}...,
		)
	}

	endpoint := fmt.Sprintf("http://%s:%d", hostname, portFlag)
	if useSSL {
		serviceArgs = append(
			serviceArgs,
			[]string{
				"--cert",
				certFlag,
				"--key",
				keyFlag,
			}...,
		)

		endpoint = fmt.Sprintf("https://%s:%d", hostname, portFlag)
	}

	theService, err := serviceControlManager.CreateService(
		constants.ServiceName,
		exepath,
		mgr.Config{
			DisplayName: constants.ServiceDisplayName,
			Description: constants.ServiceDescription,
			StartType:   mgr.StartAutomatic,
		},
		serviceArgs...,
	)

	if err != nil {
		return fmt.Errorf("failed to create service: %w", err)
	}

	defer func() {

		_ = theService.Close()
	}()

	err = wineventlog.RegisterEventSource()
	if err != nil {
		_ = theService.Delete()
		return fmt.Errorf("cannot set up event log: %w: service not installed", err)
	}

	psmodule.InstallLog.Println("Service installed")

	// Attempt to start the service
	if err := startService(theService); err != nil {
		return err
	}

	psmodule.InstallLog.Printf(`Service Installed with the following configuration:

API Key         : %s
Service Endpoint: %s

`,
		apiKey,
		endpoint,
	)

	return nil
}

// preparePVDirectory resolves the PV directory to an absolute path and creates it.
// The service runs with a different working directory (System32), so a relative
// path given at install time must be fixed before it goes into the service arguments.
func preparePVDirectory(dir string) (string, error) {

	absDir, err := filepath.Abs(dir)
	if err != nil {
		return "", fmt.Errorf("cannot resolve directory %s: %w", dir, err)
	}

	if err := os.MkdirAll(absDir, 0755); err != nil && !errors.Is(err, os.ErrExist) {
		return "", fmt.Errorf("cannot create directory %s: %w", absDir, err)
	}

	return absDir, nil
}

func startService(s *mgr.Service) error {

	const maxServiceWaitTime = time.Second * 30

	if err := s.Start(); err != nil {
		return fmt.Errorf("could not start service - check event log for details: %w", err)
	}

	psmodule.InstallLog.Println("Service starting")

	ctx, cancel := context.WithTimeout(context.Background(), maxServiceWaitTime)
	defer cancel()

	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return errors.New("timed out waiting for service to start")

		case <-ticker.C:
			stat, _ := s.Query()
			status, ok := stateMap[stat.State]
			if !ok {
				status = fmt.Sprintf("Unknown state %d", stat.State)
			}
			psmodule.InstallLog.Printf("- service status: %s", status)

			if stat.State == svc.Stopped {
				return errors.New("service stopped unexpectedly - check eventlog for errors")
			}

			if stat.State == svc.Running {
				psmodule.InstallLog.Println("Service running")
				return nil
			}
		}
	}
}

func setupCerts(certsPath string) error {

	switch {
	case sslFlag:

		if err := generateCertificates(certsPath); err != nil {
			return fmt.Errorf("error generating certificates: %w", err)
		}

		certFlag = filepath.Join(certsPath, "server.crt")
		keyFlag = filepath.Join(certsPath, "server.key")

	case certFlag != "" && keyFlag != "":

		certFlag, _ = filepath.Abs(certFlag)
		keyFlag, _ = filepath.Abs(keyFlag)

	default:
		return errors.New("both --cert and --key must have values")
	}

	if !fileExists(certFlag) {
		return fmt.Errorf("certificate %s not found", certFlag)
	}

	if !fileExists(keyFlag) {
		return fmt.Errorf("key file %s not found", keyFlag)
	}

	return nil
}

func fileExists(path string) bool {

	if _, err := os.Stat(path); err != nil {
		return false
	}

	return true
}
