# Keep feature tests mandatory when unit tests are enabled

[ADR 0017](0017-test-through-public-entry-points.md) protects the freedom to refactor by exercising public behavior. Unit tests can isolate a rule more cheaply, but they can also pass while the feature is broken. The installer and generated projects always require feature tests, and generated projects can opt into supplementary unit tests.

Every test needs an expected outcome independent of the implementation under test. A passing unit suite cannot substitute for a failing or missing feature scenario.

Feature tests may prepare fixtures and inspect externally observable state. Drive the behavior through a public entry point, never by calling a business handler, private function or repository directly. Keep internal mocks out of these scenarios.
