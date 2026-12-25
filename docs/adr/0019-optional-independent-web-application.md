# Offer an independently deployable web application

Developers building browser clients should be able to start with the same HTTP contract and a compatible toolchain in one installer run. API only remains the default. Fullstack adds a client-rendered Nuxt application in `web/` with its own dependencies, build and deployment.

This replaces the frontend exclusion in [ADR 0003](0003-one-application-with-optional-grpc.md). Keeping the applications separate costs an extra build for fullstack projects, but preserves a standalone installer and a Go backend that builds and runs without Node.js.

The browser calls the Go API through a shared typed client. The web build can run on a static host, which must serve the application when a user opens a verification or password reset link directly.
