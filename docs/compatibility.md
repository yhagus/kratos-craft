# Compatibility baseline

The initial HTTP v1 baseline is [create-nest-kit at df6b1c6](https://github.com/yhagus/create-nest-kit/blob/df6b1c68ed342f384ee2bb077bc15f19539a81a8/docs/contract.md). Review upstream changes explicitly before adopting them. Keep the [HTTP contract](contract.md), [gRPC contract](grpc-contract.md) and feature scenarios synchronized.

Compatibility covers observable HTTP behavior with equivalent runtime settings. It does not promise interchangeable database records, signing keys or sessions between independent deployments.
