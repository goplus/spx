# Shared engine downloads

`make setup-web`, `make install WEB=1` and `spx runweb` reuse a complete Web runtime in the selected worktree. If the engine needs exporting, a local editor and template ZIP can supply both inputs offline. A missing input leaves the other one intact, including a local build.

When Web setup needs published assets, it fetches one fresh release manifest for the editor and template. Each worktree checks the manifest independently. Concurrent installs share a single download per asset. The cache verifies the size and SHA-256 on every read and downloads a replacement after corruption. A missing or invalid manifest stops the download.

The launcher, `make setup` and `make download` share the same cache. Run `make download` for the host runtime or `make download PLATFORM=web` for the Web template. Downloaded files live under `spx/runtimebundle/release-assets/runtime/<version>` in the OS user cache directory, which defaults to `~/Library/Caches` on macOS. Each worktree gets independent installed files. Remove unused version directories only when no installs or launches are running.

## Control reuse

- Set `SPX_RUNTIME_CACHE` to a clean absolute path to isolate downloads, for example `SPX_RUNTIME_CACHE="$HOME/.cache/spx-test" make setup-web`.
- Run `SPX_PREPARE_FORCE_REFRESH=1 make setup-web` to bypass the cache and reinstall published Web inputs. GitHub Actions enables forced refresh by default. Set the variable to `0` to enable reuse there.
- Explicit `--asset-dir` inputs and local builds never populate the download cache.
