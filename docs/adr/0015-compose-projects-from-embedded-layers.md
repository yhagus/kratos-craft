# Compose projects from embedded layers

Embed the complete layer set with go:embed so each installer release can render projects offline. Each output path has a single owner. Reject incompatible selections and duplicate ownership before writing. Merge manifest contributions to produce dependencies, configuration, Compose services, Make targets and documentation.

Author shared code as valid Go in the standard layer-first layout. Relocate it with structured package and import rewrites to avoid maintaining four copies. Select distinct command and query implementations for CQRS. Reserve text/template for configuration and documentation.
