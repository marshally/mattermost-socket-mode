PLUGIN_ID := com.yountlabs.socket-mode
PLUGIN_VERSION := $(shell grep '"version"' plugin.json | sed 's/.*: "\(.*\)".*/\1/')

.PHONY: dist test lint check-version

dist: check-version
	rm -rf server/dist $(PLUGIN_ID)-$(PLUGIN_VERSION).tar.gz $(PLUGIN_ID)-$(PLUGIN_VERSION).tar.gz.sha256
	mkdir -p server/dist
	cd server && \
		GOOS=linux GOARCH=amd64 go build -o dist/plugin-linux-amd64 . && \
		GOOS=linux GOARCH=arm64 go build -o dist/plugin-linux-arm64 .
	tar -czf $(PLUGIN_ID)-$(PLUGIN_VERSION).tar.gz \
		plugin.json \
		server/dist/plugin-linux-amd64 \
		server/dist/plugin-linux-arm64
	shasum -a 256 $(PLUGIN_ID)-$(PLUGIN_VERSION).tar.gz > $(PLUGIN_ID)-$(PLUGIN_VERSION).tar.gz.sha256
	tar -tzf $(PLUGIN_ID)-$(PLUGIN_VERSION).tar.gz | sort

test:
	cd server && go test ./...

lint:
	cd server && go vet ./...

check-version:
	@git_tag=$$(git describe --tags --exact-match 2>/dev/null || echo ""); \
	if [ -n "$$git_tag" ] && [ "$$git_tag" != "v$(PLUGIN_VERSION)" ]; then \
		echo "ERROR: plugin.json version $(PLUGIN_VERSION) does not match git tag $$git_tag"; \
		exit 1; \
	fi
