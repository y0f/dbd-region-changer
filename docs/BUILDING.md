# Building

You need Go 1.26.12 or newer and a C compiler. Both scripts write to `dist/`.

```powershell
# Windows: needs MinGW gcc, and Inno Setup 6 for the installer
./scripts/build-windows.ps1
```

```bash
# Linux: apt install gcc libgl1-mesa-dev xorg-dev libxkbcommon-dev libwayland-dev
./scripts/build-linux.sh
```

## Testing

| Command | Checks |
|---|---|
| `CGO_ENABLED=1 go test -race ./...` | everything |
| `./scripts/test.sh` | everything but the window, without a C compiler |
| `./scripts/linux-test.sh` or `.ps1` | the Linux build, in Docker |

This locks a region against the real beacons, with real firewall rules, in a throwaway container:

```bash
docker build -f build/Dockerfile.arch-e2e -t dbd-arch-e2e .
docker run --rm --cap-add NET_ADMIN dbd-arch-e2e
```

This takes a screenshot for the README, without touching your firewall:

```bash
go run ./scripts/preview docs/img/preview.png
```
