# Architecture

The source code is authoritative. These documents describe the current components and their data flows.

- [Backend](backend.md): process, API, storage, business rules and synchronization.
- [Web frontend and iOS shell](frontend.md): routing, stores, API client and realtime updates.
- [Desktop shell](frontend.md#desktop-shell): Tauri 2 app, native transport, session ownership and Share handoff.
- [Android](android.md): native modules, local replica and synchronization.
- [Web and iOS offline support](offline.md): cached reads and queued writes.
- [Localization](locales.md): shared language files and client integration.

For setup and feature guides, see the [documentation index](../README.md). The [API reference](../../API.md) and [OpenAPI specification](../../api/openapi.yaml) describe the wire contract.
