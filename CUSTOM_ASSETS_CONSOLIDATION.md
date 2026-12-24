# Private Test 5

Optimise offers a separate folder merge for matching trees. A merge backs up
supported JSON saves, updates direct paths, repeats the dependency check and
moves selected copies to a sibling recovery directory. Keep that directory intact
for Undo. No hard links are created. No physical space is released by a move.
The scan cannot rule out external, archived, indirect or undocumented consumers.
Test only on a backed-up copy of the complete library. Check affected scenes
in game and undo the latest merge first. A selection of up to 500 copies shares a dependency check. Cached file links are for browsing only.

The following notes describe the historical public build.

# CustomAssets consolidation: design boundary

Different install folders can contain byte-identical meshes/textures while saves
refer to those different paths. Matching a folder name, file length or preview
is insufficient grounds for deleting a copy.

WILMA 1.1.0 exposes the existing read-only duplicate audit and explains the
reference problem. It performs no automatic consolidation or reference rewrite.

A future optional Windows-only workflow could reduce physical storage with NTFS
hard links while retaining every referenced path. It would need same-volume,
regular-file checks, full-content hashes, an initial backup, game-closed gating,
reviewed per-file changes, a durable rollback journal, and a restore operation
which breaks shared links by materialising independent copies. Files with existing
unknown links, reparse points or unsupported storage should be excluded.

Hard links are aliases to one file. In-place editing through any alias changes
what the other paths read. WILMA update/restore tools and third-party tools would
need to be checked for replacement-versus-in-place write behaviour. Ordinary
folder-size totals also count logical lengths rather than necessarily the
physical space saved, so the UI must distinguish those figures.

Rewriting JSON references and deleting old folders is a separate, riskier design:
it requires an exhaustive inventory of every reference format, including saves
outside the connected library and data which WILMA cannot currently parse.
Unknown references should block removal rather than be guessed.

Primary reference: https://learn.microsoft.com/en-us/windows/win32/fileio/hard-links-and-junctions
