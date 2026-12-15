# Share request validation and map errors at transport boundaries

Use Buf Protovalidate rules on Protobuf messages so HTTP and gRPC enforce equivalent request constraints. Keep business invariants and errors in the business layer. Centralized transport adapters translate failures into the create-nest-kit HTTP envelope or gRPC status and structured details, keeping protocol codes out of use cases.
