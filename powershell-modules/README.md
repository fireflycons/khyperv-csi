# powershell-modules

This directory contains a PowerShell module `khyperv-csi` which wraps Microsoft's `Hyper-V` module to perform the heavy lifting.

Given that this will be installed on the host that is running the Hyper-V service that is hosting your cluster, the `Hyper-V` module should be installed by default as part of the Hyper-V installation. You can assert its presence with the following command

```powershell
Get-Module -ListAvailable | Where-Object { $_.Name -eq 'Hyper-V' }
```

All the commands in the module that produce output produce that output as JSON such that it may be easily consumed by the Go wrapper.
## Compatibility

The Go service runs the module with `pwsh` if it is installed, otherwise with Windows PowerShell 5.1 (`powershell.exe`). All code here, including the tests, must therefore stay Windows PowerShell 5.1 compatible:

* No `??`, `?.`, ternary `a ? b : c`, pipeline chains `&&`/`||`, three-argument `Join-Path`, `ConvertFrom-Json -AsHashtable` or `ForEach-Object -Parallel`.
* Plain ASCII source files. Windows PowerShell 5.1 reads UTF-8 files without a BOM as ANSI.

PSScriptAnalyzer's `PSUseCompatibleSyntax` rule checks this, and CI runs the tests under Windows PowerShell 5.1.

## Testing

The module has a [Pester](https://pester.dev) test suite in [tests](./tests). Hyper-V is not needed: the tests run on Linux or Windows, under PowerShell 7 or Windows PowerShell 5.1.

```powershell
# Lint with PSScriptAnalyzer, then run the Pester tests.
# -InstallDependencies installs Pester 5.5+ and PSScriptAnalyzer for the current user if missing.
./powershell-modules/Invoke-Tests.ps1 -InstallDependencies

# Pester only, with code coverage
./powershell-modules/Invoke-Tests.ps1 -SkipAnalyzer -CodeCoverage
```

or `make test-powershell`. Results (NUnit XML, and JaCoCo coverage if requested) are written to `powershell-modules/TestResults`.

### How the tests work

* **The module is imported from `khyperv-csi.psm1`** with `-Prefix PV`, rather than from the manifest, because the manifest requires the real Hyper-V module. The prefix gives the same command names the Go service calls, such as `Get-PVDisk`.
* **[HyperVStubs.psm1](./tests/TestHelpers/HyperVStubs.psm1)** defines the Hyper-V and Storage cmdlets the module uses, with the real parameter names and pipeline bindings, so that Pester can mock them on machines without Hyper-V. A stub throws if it is called without being mocked. It also stubs the CIM cmdlets used for VSS shadow copies, but only where they don't exist: on Windows, tests mock the real ones, because Windows PowerShell 5.1 reads a drive's free space through `Get-CimInstance`.
* **[FakeHyperV.psm1](./tests/TestHelpers/FakeHyperV.psm1)** is an in-memory Hyper-V host: disks, VMs, SCSI controllers, attached drives and volumes. Disk files are real files under `TestDrive:` containing the disk ID, so the module's file-based lookups behave as they do on a real host.
* **[TestSetup.ps1](./tests/TestHelpers/TestSetup.ps1)** imports everything and provides `Register-FakeHyperVMocks`, which mocks every Hyper-V cmdlet with a call into the fake, plus helpers such as `New-TestStore` and `Add-TestDisk`. Each test file dot-sources it in `BeforeAll`, then calls `Reset-FakeHyperV` and `Register-FakeHyperVMocks` in `BeforeEach`.
* Machine-specific code (drive letters, free disk space) is behind small private functions such as `Get-FreeSpace`, `Test-IsSystemDrive` and `Get-DriveStorePath`, which tests mock.

Tests check the `"<GRPC_CODE> : message"` errors the Go service parses, and the JSON field names its models expect.

### Known bugs

Tests for known bugs are marked `-Tag 'KnownBug' -Skip`, with a comment naming the fix. Remove `-Skip` in the change that fixes the bug.
