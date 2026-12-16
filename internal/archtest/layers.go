package archtest

// layers maps each package of BLUEPRINT §12.2.1 to its layer by path relative
// to the module root: "." is the root package tack, and "dir/..." covers a
// tree. A package that does not exist yet never fails a check; a package that
// is missing here fails FF-01.
func layers() map[string]int {
	return map[string]int{
		"llm": 0, "observe": 0, "internal/clock": 0, "internal/ids": 0, "permission/bashrule": 0,
		"schema": 1, "models": 1, "tool": 1, "session": 1, "hook": 1, "permission": 1,
		"workspace": 1, "instructions": 1, "internal/frontmatter": 1,
		"core": 2, "provider/anthropicmsg": 2, "provider/openaichat": 2, "session/memstore": 2,
		"session/filestore": 2, "compact": 2, "skill": 2, "prompt": 2, "hook/command": 2,
		"mcpclient": 2, "tools/web": 2, "tools/interact": 2,
		"tools/coding": 2, "checkpoint": 2, "sandbox": 2, "internal/cassette": 2,
		"tacktest": 3, "internal/loop": 3, ".": 3,
		"subagent": 4, "eval": 4,
		"internal/cli": 5, "cmd/tack": 5, "examples/...": 5,
		// Not in §12.2.1 (docs/handoffs/E00-S03.md): the build-info leaf, the
		// suites hosts run beside tacktest, and the development tools.
		"internal/version": 0, "session/storetest": 2, "llm/providertest": 3,
		"internal/tools/...": 5, "internal/archtest": 5,
	}
}

// sameLayer holds R1's same-layer imports as "importer importee"; its other
// listed imports point to lower layers. cmd/tack calls cli.Main (E08-S01).
func sameLayer() map[string]bool {
	return map[string]bool{"tool schema": true, "permission tool": true, ". internal/loop": true, "cmd/tack internal/cli": true}
}

// layerOf returns the layer of the module-relative package path p.
func layerOf(table map[string]int, p string) (int, bool) {
	for key, layer := range table {
		if matches(p, key) {
			return layer, true
		}
	}
	return 0, false
}
