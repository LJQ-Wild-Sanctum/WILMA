package main

import (
	"context"
	"testing"
)

func TestOldWelcomePairBlocked(t *testing.T) {
	s := fixture(t)
	pkg := InstallPackage{Files: []InstallFile{{Hash: "bdbc1e60c5bcb5897a5ef312b6a1718d75ea2d5a91e3e06bfcafd5b0f0029a4f"}, {Hash: "c75eff44d326ac2a339c8c978937c6cfed79252fa5e326cd1e179e31ce9c76f3"}}}
	if !isWelcomeSample(&pkg) || s.classifyInstallPackage(context.Background(), s.config.Library, &pkg) == nil {
		t.Fatal("sample must be blocked outside practice")
	}
	pkg.Files[0].Hash = "unrelated"
	if isWelcomeSample(&pkg) {
		t.Fatal("misidentified another pair")
	}
}
