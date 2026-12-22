package main

func supportedSceneWorld(world string) bool {
	switch world {
	case "Showroom", "NewWildLifeMap", "OldWildLifeMap", "FisherVillage":
		return true
	}
	return false
}
