# Run the API and workers from one binary

Use one binary to keep development simple while allowing independent production scaling. Running `server` starts both roles, `server api` serves requests only and `server worker` runs background processing. Pin Asynq behind application-owned interfaces to limit the impact of changes to its pre-v1 API.
