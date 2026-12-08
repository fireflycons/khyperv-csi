//go:build windows && live

package live

import (
	. "github.com/onsi/ginkgo/v2" //nolint:revive // Ginkgo DSL
	. "github.com/onsi/gomega"    //nolint:revive // Gomega DSL
)

// The SIDs of SYSTEM and BUILTIN\Administrators, which work in any locale.
var protectedSIDs = []string{"S-1-5-18", "S-1-5-32-544"}

// installSpecs is test 1: service install and key storage.
func installSpecs() {
	Describe("1 service install", Label("Install"), func() {

		It("keeps the API key off the service's command line", func() {
			Expect(env.servicePath).NotTo(ContainSubstring("--api-key"))
		})

		It("lets only SYSTEM and Administrators read the key and private keys", func() {
			type acl struct {
				Path string
				SIDs []string
			}

			acls, err := hostAll[acl](env.host, `
$paths = @(Join-Path $env:ProgramData 'khypervprovider\apikey')
foreach ($f in 'ca.key', 'server.key') {
    $p = Join-Path $a.ServiceDir $f
    if (Test-Path -LiteralPath $p) { $paths += $p }
}
foreach ($p in $paths) {
    $sids = @((Get-Acl -LiteralPath $p).Access | ForEach-Object {
        $_.IdentityReference.Translate([Security.Principal.SecurityIdentifier]).Value
    })
    [pscustomobject]@{ Path = $p; SIDs = $sids }
}`, map[string]string{"ServiceDir": env.serviceDir})
			Expect(err).NotTo(HaveOccurred())
			Expect(acls).NotTo(BeEmpty())

			for _, a := range acls {
				By(a.Path)
				Expect(a.SIDs).NotTo(BeEmpty())
				Expect(a.SIDs).To(HaveEach(BeElementOf(protectedSIDs)), "%s grants access to others", a.Path)
			}
		})

		It("writes to the Application event log", func() {
			// The service logs every call, so look around the time its process
			// started rather than through the latest events.
			found, err := hostOne[bool](env.host, `
$svc = Get-CimInstance Win32_Service -Filter "Name='khypervprovider'"
$started = (Get-Process -Id $svc.ProcessId).StartTime
$events = Get-WinEvent -FilterHashtable @{
    LogName = 'Application'; ProviderName = 'khypervprovider'
    StartTime = $started.AddMinutes(-1); EndTime = $started.AddMinutes(2)
}
$match = $events | Where-Object {
    ($_.Message -like '*starting khypervprovider service*') -or
    (($_.Properties | ForEach-Object { $_.Value }) -like '*starting khypervprovider service*')
} | Select-Object -First 1
$null -ne $match`, nil)
			Expect(err).NotTo(HaveOccurred())
			Expect(found).To(BeTrue(), `no "starting khypervprovider service" event`)
		})
	})
}
