// Resources writes the icon, manifest and version information that the Go
// linker adds to setup: resources <icon.ico> <version> <out.syso>
package main

import (
	"log"
	"os"

	"github.com/tc-hib/winres"
	"github.com/tc-hib/winres/version"
)

func main() {
	if len(os.Args) != 4 {
		log.Fatal("usage: resources <icon.ico> <version> <out.syso>")
	}
	if err := write(os.Args[1], os.Args[2], os.Args[3]); err != nil {
		log.Fatal(err)
	}
}

func write(iconPath, ver, out string) error {
	f, err := os.Open(iconPath)
	if err != nil {
		return err
	}
	defer f.Close()
	icon, err := winres.LoadICO(f)
	if err != nil {
		return err
	}
	rs := winres.ResourceSet{}
	if err := rs.SetIcon(winres.ID(1), icon); err != nil {
		return err
	}
	rs.SetManifest(winres.AppManifest{
		ExecutionLevel:      winres.AsInvoker, // never asks for administrator rights
		DPIAwareness:        winres.DPIPerMonitorV2,
		UseCommonControlsV6: true,
	})
	vi := version.Info{}
	vi.SetFileVersion(ver)
	vi.SetProductVersion(ver)
	for key, value := range map[string]string{
		version.ProductName: "Latch", version.FileDescription: "Latch Setup", version.CompanyName: "Latch", version.ProductVersion: ver,
	} {
		if err := vi.Set(version.LangDefault, key, value); err != nil {
			return err
		}
	}
	rs.SetVersionInfo(vi)
	o, err := os.Create(out)
	if err != nil {
		return err
	}
	if err := rs.WriteObject(o, winres.ArchAMD64); err != nil {
		o.Close()
		return err
	}
	return o.Close()
}
