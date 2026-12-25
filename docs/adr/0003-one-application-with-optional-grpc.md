# Generate one modular API with optional gRPC

[ADR 0019](0019-optional-independent-web-application.md) supersedes the frontend exclusion. The backend and transport decisions still apply.

Each project delivers one deployable backend with authentication, authorization, users, roles and sessions built in. HTTP is required for existing clients. The default adds gRPC using the same Protobuf definitions and business logic, while HTTP-only projects can omit the gRPC server.

The installer generates neither a frontend nor a distributed set of services.
