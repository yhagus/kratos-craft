# Target Kratos v3 with explicit constructor wiring

Use the latest stable Kratos v3 release at implementation time and pin it in generated projects. The upstream template uses Wire, but Google archived the original project. Generate explicit constructor calls and cleanup in `cmd/server` so the compiler checks dependencies without requiring another code generator or a maintained fork.
