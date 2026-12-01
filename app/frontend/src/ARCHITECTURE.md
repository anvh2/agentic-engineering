# Frontend boundaries

- main.ts: application entry point; loads authoritative state through Wails before mounting.
- controller.ts: DOM event handling. Every mutation calls a Go command and renders its result.
- view-context.ts: shared view selectors and rendering helpers.
- pages/ and work/: page renderers; the Working board and issue detail are React.
- components/: reusable layout, dialog and primitives.
- services/: typed adapters over the generated Wails bindings, and the read-only
  import of records that earlier builds kept in browser storage.
- types.ts: view state shapes mirrored from the Go store.

SQLite, owned by Go, is the single source of truth. The frontend writes nothing
to browser storage and ships no sample data. A browser preview (`npm run dev`)
shows empty views because no store is available.
