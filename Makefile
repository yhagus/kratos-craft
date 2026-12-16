# Developer commands for the installer. Generated projects ship their own.

PLAYGROUND ?= .playground
NAME ?= app

# answer passes --flag value for an installer answer given on the make
# command line, so environment variables such as CI=true are ignored.
answer = $(if $(filter command line,$(origin $(2))),--$(1) $($(2)))

.PHONY: test test-short vet matrix playground
test:
	go test -count=1 -timeout 40m ./...

test-short:
	go test -count=1 -short ./...

vet:
	go vet ./...

# Generates, builds, regenerates and feature-tests application combos in
# Docker: MATRIX=pairwise for the pull request subset, MATRIX=full for the
# release gate over all 40. SHARD=index/count runs one part, for example
# make matrix MATRIX=full SHARD=0/10. A failure names the installer flags
# that reproduce it.
MATRIX ?= pairwise
matrix:
	KRATOS_CRAFT_MATRIX=$(MATRIX) KRATOS_CRAFT_MATRIX_SHARD=$(SHARD) \
		go test -count=1 -timeout 6h -v -run '^TestApplicationMatrix$$' ./tests/installer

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
