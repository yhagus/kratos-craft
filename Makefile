# Developer commands for the installer. Generated projects ship their own.

PLAYGROUND ?= .playground
NAME ?= app

# answer passes --flag value for an installer answer given on the make
# command line, so environment variables such as CI=true are ignored.
answer = $(if $(filter command line,$(origin $(2))),--$(1) $($(2)))

.PHONY: test test-short vet playground
test:
	go test -count=1 -timeout 40m ./...

test-short:
	go test -count=1 -short ./...

vet:
	go vet ./...

# Generates $(PLAYGROUND)/$(NAME) from the working tree, replacing an earlier
# one. TRANSPORT, DB, ORM, PATTERN, LAYOUT, DEV_ENV and CI override the
# installer's defaults (a lone DB selects its only data access option), for
# example: make playground DB=mysql ORM=sqlc LAYOUT=feature
playground:
	rm -rf "$(PLAYGROUND)/$(NAME)"
	go run ./cmd/kratos-craft "$(PLAYGROUND)/$(NAME)" --yes --no-git \
		$(call answer,transport,TRANSPORT) $(call answer,db,DB) \
		$(call answer,orm,ORM) $(call answer,pattern,PATTERN) \
		$(call answer,layout,LAYOUT) $(call answer,dev-env,DEV_ENV) \
		$(call answer,ci,CI)
