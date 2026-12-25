# Test optional project choices separately from backend combos

Crossing project type, unit tests and Project Guide with every render in [ADR 0018](0018-separate-render-and-runtime-coverage.md) would increase the matrix from 240 to 1,920 renders without changing the 40 backend combos. Keep the existing backend checks, verify each optional choice independently and exercise representative combinations together.

This can miss interactions in untested combinations. Require a full browser journey against the real generated API before release to cover the boundary between the web application and the backend.
