# Name types in their package context

The layer-first layout follows Kratos conventions with `biz.UserRepo`, `biz.UserUsecase`, `service.UserService` and the unexported `data.userRepo`. In the feature-first layout, `internal/user` owns `user.User`, `user.Repository` and `user.Usecase` directly, with `data` and `service` subpackages. This keeps the feature visible at call sites without adding a separate biz package per feature.
