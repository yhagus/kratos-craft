# Give each application one Dockerfile and develop with one Compose file

The root of a Fullstack project held three Dockerfiles, two of them for development, and two Compose files that were merged at run time. The web application had no production image, and its development image was built from files outside `web/`. Each application now has one Dockerfile in its own directory. Its last stage is the production image, and in Docker development it also has a stage named `dev` that no production stage uses. `compose.yaml` is the only Compose file and serves development alone.

`web/` therefore holds everything its images need, and the API image still leaves `web/` out. The web image serves the static build with nginx. A static host remains possible, as [ADR 0019](0019-optional-independent-web-application.md) says. The address of the API is part of the static files, so each address needs an image of its own.
