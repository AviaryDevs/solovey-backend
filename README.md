# Solovey Backend

Solovey Backend is the Panel control plane library used by Solovey UI. It owns authenticated HTTP adapters, Panel administrator security, browser sessions and CSRF, settings and encrypted values, audit storage, SQLite admission and migration coordination, data lifecycle operations, VPN user persistence and credential/device commands, accounting and IP admission, and subscription publishing.

Subscription admission, format security gates, output caching, HTTP status/header behavior and listener lifetime belong to Backend. Product composition supplies provider-native rendering and the existing listener/AutoHTTPS owners through typed ports.

The frontend HTTP runtime accepts the Product-selected fs.FS bundle, validates its entry and asset tree, and serves assets with the existing missing-chunk rejection and overlay precedence. Product composition supplies installed Component asset directories and retains their metadata authority.

The Product composes the library into its existing executable. Component lifecycle, network configuration, privileged operations, frontend assets and signed Product updates remain with their semantic owners. Data lifecycle receives narrow installed-owner, backup and resource-admission ports; it uses the existing Panel database authority.

Use `github.com/AviaryDevs/solovey-backend` with the Contracts and Host versions pinned in [`go.mod`](go.mod). Existing Backend tags through `v0.1.5` retain their original module paths. Pin an exact version and migrate all first-party imports together; do not mix the two module paths in one build. Repository separation does not require another daemon or listener.

For source qualification, use Go 1.26.11 with cgo enabled:

```sh
GOWORK=off GOFLAGS=-mod=readonly go test -race -count=1 -timeout=15m ./...
GOWORK=off GOFLAGS=-mod=readonly go vet ./...
node tools/verify-source.mjs
```

Independent CI runs ordinary tests, race tests, vet, module checks and source provenance on Linux and Windows. Product integration tests separately cover the actual frontend bundle, ComponentHost, providers, profiles and Backup/Restore composition.

Source exports retain GPL v3 licensing and the original Solovey UI attribution. See LICENSE, NOTICE and SOURCE_PROVENANCE.json for the source identity and file hashes.
