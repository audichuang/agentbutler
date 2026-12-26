//go:debug x509usefallbackroots=1

// Command restcli is agentbutler that trusts only the CA in $AGHUB_MEMORY_CA, so
// that ci/memory can answer for api.github.com on every OS.
package main

import (
	"crypto/x509"
	"os"

	"github.com/audichuang/agentbutler/go/internal/cli"
)

func main() {
	pem, err := os.ReadFile(os.Getenv("AGHUB_MEMORY_CA"))
	roots := x509.NewCertPool()
	if err != nil || !roots.AppendCertsFromPEM(pem) {
		panic("AGHUB_MEMORY_CA holds no certificate")
	}
	x509.SetFallbackRoots(roots)
	os.Exit(cli.Run(os.Args[1:], os.Stdout, os.Stderr))
}
