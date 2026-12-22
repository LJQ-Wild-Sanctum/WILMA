# Release evidence

## 1.4.1 Windows x64

The native Windows test artifact and the packaged executable matched byte for byte. The signature on the update manifest and the ten checksums inside the release package were verified. See [VERIFY.md](VERIFY.md).

## 1.4.2 source candidate

This source has different embedded artwork and a new version. Before shipping, run both repository workflows and test an isolated Windows profile with the loader, optional tutorials, website handoff, ordinary downloads and update recovery. Verify the final ZIP, EXE and signed manifest together. Keep release evidence separate for each version.
