// Copies the approved Wilma face icon to the legacy resource filename.
// For artwork regeneration, run node tools/prepare-mascots.cjs first.
package main

import "os"

func main() {
	b, e := os.ReadFile("assets/wilma.ico")
	if e != nil {
		panic(e)
	}
	if e = os.WriteFile("assets/studio.ico", b, 0644); e != nil {
		panic(e)
	}
}
