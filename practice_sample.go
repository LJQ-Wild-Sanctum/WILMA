package main

// The two synthetic files from older test builds must never ship into the game.
func isWelcomeSample(p *InstallPackage) bool {
	if len(p.Files) != 2 {
		return false
	}
	var scene, preview bool
	for _, f := range p.Files {
		switch f.Hash {
		case "bdbc1e60c5bcb5897a5ef312b6a1718d75ea2d5a91e3e06bfcafd5b0f0029a4f":
			scene = true
		case "c75eff44d326ac2a339c8c978937c6cfed79252fa5e326cd1e179e31ce9c76f3":
			preview = true
		}
	}
	return scene && preview
}
