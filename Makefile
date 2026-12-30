SHELL := /bin/bash
export PATH := /opt/homebrew/bin:$(PATH)

WEB_DIST := server/internal/webui/dist
VERSION  ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
# WatchMyMedia's OpenSubtitles API key, from a CI secret on release builds;
# builds without it have no online subtitles.
OPENSUBTITLES_API_KEY ?=
LDFLAGS  = -s -w -X main.version=$(VERSION) -X main.openSubtitlesKey=$(OPENSUBTITLES_API_KEY)
# Every build of the server runs this first: it puts the release's notes from
# CHANGELOG.md where the server embeds them, and none for a version that is no
# release's (deploy/release/embed-notes.sh).
EMBED_NOTES = deploy/release/embed-notes.sh $(VERSION)

.PHONY: help dev web-dev gen gen-sqlc gen-api web build build-universal release ffmpeg-macos ffmpeg-windows windows-app windows-installer windows-test macos-app macos-dmg test bench lint docker docker-up clean fixture fixture-serve apple-api apple-gen apple-test apple-build apple-test-sim apple-archive apple-upload apple-tv-archive apple-tv-upload apple-e2e apple-tv-build apple-tv-test-sim apple-tv-test-sim-ci apple-build-release apple-tv-build-release apple-perf agents-check server-deps android-verify-metadata
.PHONY: streaming-check release-tag worker-examples

PLATFORMS := darwin/arm64 darwin/amd64 linux/amd64 linux/arm64 windows/amd64

help: ## Show targets
	@grep -hE '^[a-zA-Z_-]+:.*?## ' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*?## "}; {printf "  %-12s %s\n", $$1, $$2}'

dev: ## Run the Go server with hot reload (data dir: ./data)
	cd server && air

web-dev: ## Run the Vite dev server (proxies /api to :27587)
	cd web && pnpm dev

gen: gen-sqlc gen-api ## Regenerate sqlc code and the web API types

gen-sqlc: ## Regenerate Go query code from internal/db/queries
	cd server && sqlc generate

gen-api: ## Dump OpenAPI (web types, and api/ for the native apps) and regenerate web/src/api/schema.d.ts
	mkdir -p api
	cd server && go run ./cmd/server openapi > ../api/openapi.json
	cd server && go run ./cmd/server openapi -3.0 > ../api/openapi-3.0.json
	cp api/openapi.json web/src/api/openapi.json
	cd web && pnpm gen:api

worker-examples: ## Write deploy/workers, the examples of what starts a transcoding worker, from the server's templates
	cd server && go run ./internal/workers/startup/examples ../deploy/workers

# The iPhone app (apple/). SIM names the simulator xcodebuild uses;
# without one by that name, apple/scripts/simulator.sh picks the newest iPhone Pro.
SIM ?= iPhone 17 Pro
# The Apple TV app (apple/TV), on TV_SIM or the newest Apple TV 4K.
TV_SIM ?= Apple TV 4K (4th generation)
# Optional CI override for verbose Xcode diagnostics; empty keeps local defaults.
APPLE_TV_TEST_DIAGNOSTICS ?=
# Extra xcodebuild arguments for the simulator tests (CI turns coverage off).
APPLE_TEST_FLAGS ?=
APPLE_DERIVED := apple/build/DerivedData
APPLE_GEN := apple/Tools/.build/release/swift-openapi-generator
# Simulator builds are signed to run locally (ad hoc, no account or profile):
# unsigned, the Keychain refuses the app (errSecMissingEntitlement), so the
# sign-in would not survive a relaunch.
APPLE_SIM_SIGNING := CODE_SIGN_IDENTITY=- CODE_SIGN_STYLE=Manual DEVELOPMENT_TEAM= PROVISIONING_PROFILE_SPECIFIER=

apple-api: ## Regenerate the Swift API client in apple/Kit/Sources/WMMAPI from api/openapi.json (after gen-api)
	cd apple/Tools && swift build --product swift-openapi-generator -c release
	mkdir -p apple/build && python3 -I apple/scripts/openapi-for-swift.py api/openapi.json apple/build/openapi-swift.json
	rm -rf apple/Kit/Sources/WMMAPI/Generated
	$(APPLE_GEN) generate apple/build/openapi-swift.json --config apple/Kit/Sources/WMMAPI/openapi-generator-config.yaml --output-directory apple/Kit/Sources/WMMAPI/Generated
	python3 -I apple/scripts/open-response-enums.py api/openapi.json apple/Kit/Sources/WMMAPI/Generated

# VERSION, only when given here (its default, git describe, is no release),
# writes that release's version into the project for archiving in Xcode.
apple-gen: ## Generate apple/WatchMyMedia.xcodeproj from apple/project.yml (needs xcodegen; VERSION=vX.Y.Z sets its version)
	$(if $(filter command line,$(origin VERSION)),apple/scripts/generate.sh $(VERSION),cd apple && xcodegen generate --quiet)

apple-test: ## Run the Kit's unit tests on this Mac (no simulator)
	cd apple/Kit && swift test

apple-build: apple-gen ## Build the iPhone app for the simulator -> apple/build/DerivedData
	xcodebuild -project apple/WatchMyMedia.xcodeproj -scheme WatchMyMedia -destination 'generic/platform=iOS Simulator' \
	  -derivedDataPath $(APPLE_DERIVED) $(APPLE_SIM_SIGNING) build

apple-test-sim: apple-gen ## Build the app and run every test on the $(SIM) simulator
	id=$$(apple/scripts/simulator.sh "$(SIM)") && \
	{ xcrun simctl boot "$$id" 2>/dev/null || true; } && \
	rm -rf apple/build/Tests.xcresult && \
	xcodebuild -project apple/WatchMyMedia.xcodeproj -scheme WatchMyMedia -destination "platform=iOS Simulator,id=$$id" \
	  -derivedDataPath $(APPLE_DERIVED) -resultBundlePath apple/build/Tests.xcresult $(APPLE_SIM_SIGNING) $(APPLE_TEST_FLAGS) test

# CI's way to run the same tests: two targets, with the Release build between
# them, so that every build is done before a simulator boots. On GitHub's
# three-core runners a simulator's first boot takes minutes, and what compiles
# meanwhile takes two to three times as long: the Debug build took 215 s with
# nothing booted and 409 to 690 s beside the boot (runs of 2026-11-20). So
# these boot nothing, and xcodebuild boots the simulator when the tests
# start. apple-test-sim is as it was: this was measured on the runners, not on
# a Mac whose simulators have booted before.
apple-build-for-testing: apple-gen ## Build the app and its tests for the $(SIM) simulator, booting nothing (as CI does)
	id=$$(apple/scripts/simulator.sh "$(SIM)") && \
	xcodebuild -project apple/WatchMyMedia.xcodeproj -scheme WatchMyMedia -destination "platform=iOS Simulator,id=$$id" \
	  -derivedDataPath $(APPLE_DERIVED) $(APPLE_SIM_SIGNING) $(APPLE_TEST_FLAGS) build-for-testing

apple-test-without-building: ## Run every test apple-build-for-testing built, on the $(SIM) simulator (as CI does)
	id=$$(apple/scripts/simulator.sh "$(SIM)") && \
	rm -rf apple/build/Tests.xcresult && \
	xcodebuild -project apple/WatchMyMedia.xcodeproj -scheme WatchMyMedia -destination "platform=iOS Simulator,id=$$id" \
	  -derivedDataPath $(APPLE_DERIVED) -resultBundlePath apple/build/Tests.xcresult $(APPLE_TEST_FLAGS) test-without-building

apple-tv-build: apple-gen ## Build the Apple TV app for the simulator -> apple/build/DerivedData
	xcodebuild -project apple/WatchMyMedia.xcodeproj -scheme 'WatchMyMedia TV' -destination 'generic/platform=tvOS Simulator' \
	  -derivedDataPath $(APPLE_DERIVED) $(APPLE_SIM_SIGNING) build

apple-tv-test-sim: apple-gen ## Build the Apple TV app and run every test on the $(TV_SIM) simulator
	id=$$(apple/scripts/simulator.sh "$(TV_SIM)" appletv) && \
	{ xcrun simctl boot "$$id" 2>/dev/null || true; } && \
	rm -rf apple/build/TVTests.xcresult && \
	xcodebuild -project apple/WatchMyMedia.xcodeproj -scheme 'WatchMyMedia TV' -destination "platform=tvOS Simulator,id=$$id" \
	  -derivedDataPath $(APPLE_DERIVED) -resultBundlePath apple/build/TVTests.xcresult $(APPLE_SIM_SIGNING) $(APPLE_TEST_FLAGS) \
	  $(if $(APPLE_TV_TEST_DIAGNOSTICS),-collect-test-diagnostics $(APPLE_TV_TEST_DIAGNOSTICS)) test

# CI's way to run the same tests: build once, run the
# Kit's tests, then the remote UI tests on their own. Both runs go ahead, and
# either failing fails the target. Results: TVTests.xcresult (Kit),
# TVUITests.xcresult (UI). The build and the tests are a target each, and
# neither boots the simulator before the build, as for the iPhone app above:
# CI builds Release between them. apple-tv-test-sim-ci runs one after the
# other. TV_UI_WORKERS above 1 runs the UI tests on that many
# clones of the simulator. That helps on a Mac with cores to spare, not on
# GitHub's three-core runner: there two clones made every test two to three
# times slower, and the UI tests took no less time (runs of 2026-11-12 and
# 2026-11-14), so CI keeps one.
#
# CI splits the UI tests between two jobs instead: TV_UI_SHARD=1/2 runs the
# first share of the test classes (apple/scripts/tv-ui-shard.py shares them out
# by test count), and TV_KIT_TESTS=no leaves the Kit's tests to the other job.
# TV_UI_TESTS=no runs the Kit's tests alone, as CI does for a change that
# only regenerates the API client.
TV_UI_WORKERS ?= 1
TV_UI_SHARD ?=
TV_KIT_TESTS ?= yes
TV_UI_TESTS ?= yes
comma := ,
# A share that does not exist fails here, before the build.
apple-tv-build-for-testing: apple-gen ## Build the Apple TV app and its tests for the $(TV_SIM) simulator, booting nothing (as CI does)
	$(if $(TV_UI_SHARD),python3 -I apple/scripts/tv-ui-shard.py $(subst /, ,$(TV_UI_SHARD)) >/dev/null &&) \
	id=$$(apple/scripts/simulator.sh "$(TV_SIM)" appletv) && \
	xcodebuild -project apple/WatchMyMedia.xcodeproj -scheme 'WatchMyMedia TV' -destination "platform=tvOS Simulator,id=$$id" \
	  -derivedDataPath $(APPLE_DERIVED) $(APPLE_SIM_SIGNING) $(APPLE_TEST_FLAGS) build-for-testing

apple-tv-test-without-building: ## The Kit tests and the UI tests apart, on what apple-tv-build-for-testing built (TV_UI_SHARD=1/2 for half the UI tests)
	$(if $(filter yes,$(TV_KIT_TESTS) $(TV_UI_TESTS)),,$(error TV_KIT_TESTS=no and TV_UI_TESTS=no leave no test to run))
	ui_tests="$$($(if $(TV_UI_SHARD),python3 -I apple/scripts/tv-ui-shard.py $(subst /, ,$(TV_UI_SHARD)),echo -only-testing:WatchMyMediaTVUITests))" && \
	[ -n "$$ui_tests" ] && \
	id=$$(apple/scripts/simulator.sh "$(TV_SIM)" appletv) && \
	rm -rf apple/build/TVTests.xcresult apple/build/TVUITests.xcresult && \
	{ kit=0; ui=0; \
	  $(if $(filter yes,$(TV_KIT_TESTS)),xcodebuild -project apple/WatchMyMedia.xcodeproj -scheme 'WatchMyMedia TV' -destination "platform=tvOS Simulator$(comma)id=$$id" \
	    -derivedDataPath $(APPLE_DERIVED) -resultBundlePath apple/build/TVTests.xcresult $(APPLE_TEST_FLAGS) \
	    $(if $(APPLE_TV_TEST_DIAGNOSTICS),-collect-test-diagnostics $(APPLE_TV_TEST_DIAGNOSTICS)) \
	    -skip-testing:WatchMyMediaTVUITests test-without-building || kit=$$?;) \
	  $(if $(filter yes,$(TV_UI_TESTS)),xcodebuild -project apple/WatchMyMedia.xcodeproj -scheme 'WatchMyMedia TV' -destination "platform=tvOS Simulator$(comma)id=$$id" \
	    -derivedDataPath $(APPLE_DERIVED) -resultBundlePath apple/build/TVUITests.xcresult $(APPLE_TEST_FLAGS) \
	    $(if $(APPLE_TV_TEST_DIAGNOSTICS),-collect-test-diagnostics $(APPLE_TV_TEST_DIAGNOSTICS)) \
	    $$ui_tests \
	    $(if $(filter-out 1,$(TV_UI_WORKERS)),-parallel-testing-enabled YES -parallel-testing-worker-count $(TV_UI_WORKERS)) \
	    test-without-building || ui=$$?;) \
	  echo "Kit tests: exit $$kit; UI tests: exit $$ui"; \
	  [ $$kit -eq 0 ] && [ $$ui -eq 0 ]; }

apple-tv-test-sim-ci: apple-tv-build-for-testing apple-tv-test-without-building ## Build once, then the Kit tests and the UI tests apart on the $(TV_SIM) simulator (TV_UI_SHARD=1/2 for half the UI tests)

# The Release configuration for devices, unsigned: what an archive compiles
# (optimised, no DEBUG, so no fakes), without signing. CI runs both, so a
# release-only break shows before a tag. No coverage, as in an archive (the
# scheme's test coverage otherwise instruments the build). The check then
# fails without the privacy manifest or with the fakes' code in the binary.
apple-build-release: apple-gen ## Build the iPhone app in Release for devices, unsigned (as CI does)
	xcodebuild -project apple/WatchMyMedia.xcodeproj -scheme WatchMyMedia -configuration Release -destination 'generic/platform=iOS' \
	  -derivedDataPath $(APPLE_DERIVED) CLANG_COVERAGE_MAPPING=NO CODE_SIGNING_ALLOWED=NO build
	apple/scripts/check-release-binary.sh $(APPLE_DERIVED)/Build/Products/Release-iphoneos/WatchMyMedia.app

apple-tv-build-release: apple-gen ## Build the Apple TV app in Release for devices, unsigned (as CI does)
	xcodebuild -project apple/WatchMyMedia.xcodeproj -scheme 'WatchMyMedia TV' -configuration Release -destination 'generic/platform=tvOS' \
	  -derivedDataPath $(APPLE_DERIVED) CLANG_COVERAGE_MAPPING=NO CODE_SIGNING_ALLOWED=NO build
	apple/scripts/check-release-binary.sh $(APPLE_DERIVED)/Build/Products/Release-appletvos/WatchMyMediaTV.app

# apple-perf measures a signed-in launch and scrolling Home and Movies on
# $(SIM), and a launch on $(TV_SIM), five runs each, on the fakes (so Debug
# builds). Not in CI: the numbers need a quiet Mac.
apple-perf: apple-gen ## Measure launch and scrolling on $(SIM) and $(TV_SIM) (Debug, fakes) -> apple/build/Perf.xcresult, TVPerf.xcresult
	id=$$(apple/scripts/simulator.sh "$(SIM)") && \
	{ xcrun simctl boot "$$id" 2>/dev/null || true; } && \
	rm -rf apple/build/Perf.xcresult && \
	TEST_RUNNER_WMM_PERF=1 xcodebuild -project apple/WatchMyMedia.xcodeproj -scheme WatchMyMediaE2E -destination "platform=iOS Simulator,id=$$id" \
	  -derivedDataPath $(APPLE_DERIVED) -resultBundlePath apple/build/Perf.xcresult $(APPLE_SIM_SIGNING) \
	  -only-testing:WatchMyMediaUITests/PerformanceTests test
	id=$$(apple/scripts/simulator.sh "$(TV_SIM)" appletv) && \
	{ xcrun simctl boot "$$id" 2>/dev/null || true; } && \
	rm -rf apple/build/TVPerf.xcresult && \
	TEST_RUNNER_WMM_PERF=1 xcodebuild -project apple/WatchMyMedia.xcodeproj -scheme 'WatchMyMedia TV' -destination "platform=tvOS Simulator,id=$$id" \
	  -derivedDataPath $(APPLE_DERIVED) -resultBundlePath apple/build/TVPerf.xcresult $(APPLE_SIM_SIGNING) \
	  -only-testing:WatchMyMediaTVUITests/PerformanceTests test

# apple-e2e runs the app on $(SIM) against a server: E2E_SERVER as typed on
# Connect to your server (from the simulator, localhost is this Mac), and an
# account on it. It starts from a fresh install, so that screen shows first.
E2E_SERVER ?= localhost:27588
E2E_USER ?= viewer
E2E_PASSWORD ?= fixture-viewer-1

apple-e2e: apple-gen ## Run the app end to end on $(SIM) against E2E_SERVER (default: the fixture server) -> apple/build/E2E.xcresult
	id=$$(apple/scripts/simulator.sh "$(SIM)") || exit 1; \
	xcrun simctl boot "$$id" 2>/dev/null; xcrun simctl uninstall "$$id" media.watchmy.client 2>/dev/null; xcrun simctl keychain "$$id" reset; \
	rm -rf apple/build/E2E.xcresult && \
	TEST_RUNNER_WMM_E2E_SERVER="$(E2E_SERVER)" TEST_RUNNER_WMM_E2E_USER="$(E2E_USER)" TEST_RUNNER_WMM_E2E_PASSWORD="$(E2E_PASSWORD)" \
	xcodebuild -project apple/WatchMyMedia.xcodeproj -scheme WatchMyMediaE2E -destination "platform=iOS Simulator,id=$$id" \
	  -derivedDataPath $(APPLE_DERIVED) -resultBundlePath apple/build/E2E.xcresult $(APPLE_SIM_SIGNING) test

# Signing for apple-upload and apple-tv-upload: an App Store Connect API key
# (README, "Releasing the iPhone app"). Without ASC_KEY_PATH, Xcode uses the
# accounts signed in on this Mac.
APPLE_AUTH = $(if $(ASC_KEY_PATH),-authenticationKeyPath $(ASC_KEY_PATH) -authenticationKeyID $(ASC_KEY_ID) -authenticationKeyIssuerID $(ASC_ISSUER_ID))

# Both apps are archived without a certificate and signed when exported, with
# Apple Distribution and an App Store profile (apple/ExportOptions.plist).
# - iPhone: an archive signed in the usual way signs with an Apple Development
#   certificate, and a release runner starts with none in its keychain, so
#   Xcode asked Apple for a new one on every release until the team reached
#   its limit (v1.7.0: "Choose a certificate to revoke"). With the API key the
#   export signs in the cloud and makes no certificate.
# - Apple TV: with no Apple TV registered to the team, Xcode can't make the
#   tvOS development profile a signed archive needs ("Your team has no
#   devices"); an App Store profile needs no device.
# The export signs each bundle with the entitlements its archived signature
# has, plus the App Store's own (application-identifier, beta-reports-active).
# An unsigned bundle has none, so a bundle with an entitlements file is signed
# ad hoc with it after archiving, extensions before the app that holds them:
# the Apple TV app and its Top Shelf extension, whose App Group every upload
# from 1.8.7 to 1.10.0 lacked, and the iPhone app and its widget extension.
# codesign won't sign a bundle with unsigned code inside, so the iPhone app's
# frameworks are signed ad hoc first; the export signs everything again.
apple-archive: apple-gen ## Archive the iPhone app for the App Store, unsigned (VERSION=vX.Y.Z) -> apple/build/WatchMyMedia.xcarchive
	versions=$$(apple/scripts/version.sh $(VERSION)) && \
	xcodebuild -project apple/WatchMyMedia.xcodeproj -scheme WatchMyMedia -configuration Release -destination 'generic/platform=iOS' \
	  -archivePath apple/build/WatchMyMedia.xcarchive CODE_SIGNING_ALLOWED=NO $$versions archive
	app=apple/build/WatchMyMedia.xcarchive/Products/Applications/WatchMyMedia.app && \
	for framework in "$$app"/Frameworks/*.framework; do codesign -f -s - "$$framework"; done && \
	codesign -f -s - --entitlements apple/Widgets/Widgets.entitlements "$$app/PlugIns/WatchMyMediaWidgets.appex" && \
	codesign -f -s - --entitlements apple/App/WatchMyMedia.entitlements "$$app"

apple-upload: apple-archive ## Sign the iPhone archive for the App Store and upload it to TestFlight (VERSION=vX.Y.Z)
	xcodebuild -exportArchive -archivePath apple/build/WatchMyMedia.xcarchive -exportOptionsPlist apple/ExportOptions.plist \
	  -exportPath apple/build/export -allowProvisioningUpdates $(APPLE_AUTH)

apple-tv-archive: apple-gen ## Archive the Apple TV app for the App Store, unsigned (VERSION=vX.Y.Z) -> apple/build/WatchMyMediaTV.xcarchive
	versions=$$(apple/scripts/version.sh $(VERSION)) && \
	xcodebuild -project apple/WatchMyMedia.xcodeproj -scheme 'WatchMyMedia TV' -configuration Release -destination 'generic/platform=tvOS' \
	  -archivePath apple/build/WatchMyMediaTV.xcarchive CODE_SIGNING_ALLOWED=NO $$versions archive
	app=apple/build/WatchMyMediaTV.xcarchive/Products/Applications/WatchMyMediaTV.app && \
	codesign -f -s - --entitlements apple/TopShelf/TopShelf.entitlements "$$app/PlugIns/WatchMyMediaTopShelf.appex" && \
	codesign -f -s - --entitlements apple/TV/WatchMyMediaTV.entitlements "$$app"

apple-tv-upload: apple-tv-archive ## Sign the Apple TV archive for the App Store and upload it to TestFlight (VERSION=vX.Y.Z)
	xcodebuild -exportArchive -archivePath apple/build/WatchMyMediaTV.xcarchive -exportOptionsPlist apple/ExportOptions.plist \
	  -exportPath apple/build/export-tv -allowProvisioningUpdates $(APPLE_AUTH)

web: ## Build the web app and copy it into the server for embedding
	cd web && pnpm install --frozen-lockfile && pnpm build
	rm -rf $(WEB_DIST)/*
	cp -R web/dist/. $(WEB_DIST)/

build: web ## Build a native binary with the web UI embedded -> bin/watchmymedia
	$(EMBED_NOTES)
	cd server && CGO_ENABLED=0 go build -trimpath -ldflags="$(LDFLAGS)" -o ../bin/watchmymedia ./cmd/server

ffmpeg-macos: ## Download the pinned ffmpeg build for macOS into build/ffmpeg/darwin-{arm64,amd64}
	deploy/macos/fetch-ffmpeg.sh arm64
	deploy/macos/fetch-ffmpeg.sh amd64

ffmpeg-windows: ## Download the pinned ffmpeg build for Windows into build/ffmpeg/windows-amd64
	deploy/macos/fetch-ffmpeg.sh windows-amd64

windows-app: web ffmpeg-windows ## Build the Windows x64 tray app with the server and FFmpeg -> build/windows-app
	VERSION=$(VERSION) windows/build.sh

windows-installer: windows-app ## Build the development Windows x64 NSIS installer -> build/windows-installer
	VERSION=$(VERSION) windows/installer.sh

windows-test: ## Test the Windows app supervisor on this host and vet the Windows code
	cd windows && go test -race ./... && GOOS=windows GOARCH=amd64 go vet ./...

macos-app: build ## Build the menu bar app for this Mac -> build/WatchMyMedia.app
	deploy/macos/fetch-ffmpeg.sh $(shell uname -m | sed 's/x86_64/amd64/')
	VERSION=$(VERSION) macos/build-app.sh

# A release's also has the worker's installer: macos/updater-flags.sh gives it
# the feed's key, the signing team and the app's identifier.
build-universal: web ## Build a universal (arm64 + x86_64) macOS binary -> bin/watchmymedia
	mkdir -p bin build
	$(EMBED_NOTES)
	@updater=$$(macos/updater-flags.sh) || exit 1; \
	[ -n "$$updater" ] && echo "with the worker's installer" || echo "without the worker's installer (no feed key or Developer ID)"; \
	for arch in arm64 amd64; do \
	  echo "building build/watchmymedia-$$arch"; \
	  (cd server && CGO_ENABLED=0 GOOS=darwin GOARCH=$$arch go build -trimpath -ldflags="$(LDFLAGS) $$updater" -o ../build/watchmymedia-$$arch ./cmd/server) || exit 1; \
	done
	lipo -create build/watchmymedia-arm64 build/watchmymedia-amd64 -output bin/watchmymedia

macos-dmg: build-universal ffmpeg-macos ## Universal app, signed and notarized when configured -> dist/WatchMyMedia-<version>.dmg
	UNIVERSAL=1 VERSION=$(VERSION) macos/build-app.sh
	VERSION=$(VERSION) macos/make-dmg.sh

release: web ffmpeg-macos ffmpeg-linux ffmpeg-windows ## Cross-compile binaries for every platform into dist/ (every archive includes ffmpeg)
	rm -rf dist && mkdir -p dist
	$(EMBED_NOTES)
	@for p in $(PLATFORMS); do \
	  os=$${p%/*}; arch=$${p#*/}; ext=""; [ "$$os" = windows ] && ext=".exe"; \
	  out=dist/watchmymedia-$(VERSION)-$$os-$$arch; \
	  echo "building $$out$$ext"; \
	  (cd server && CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch go build -trimpath -ldflags="$(LDFLAGS)" -o ../$$out$$ext ./cmd/server) || exit 1; \
	  if [ "$$os" = windows ]; then (cd dist && zip -q $$(basename $$out).zip $$(basename $$out)$$ext && rm $$(basename $$out)$$ext) && \
	    zip -q -j $$out.zip build/ffmpeg/windows-$$arch/ffmpeg.exe build/ffmpeg/windows-$$arch/ffprobe.exe build/ffmpeg/windows-$$arch/VERSION deploy/macos/FFMPEG-LICENSE.md; \
	  else tar -czf $$out.tar.gz -C dist $$(basename $$out) -C ../build/ffmpeg/$$os-$$arch ffmpeg ffprobe VERSION -C ../../../deploy/macos FFMPEG-LICENSE.md && rm $$out; fi; \
	done
	@ls -la dist

# The server's Debian, Ubuntu and Fedora packages: ffmpeg-linux, linux-packages,
# linux-smoke-packages and linux-packages-smoke are in deploy/linux/packages.mk,
# so that CI's Linux package jobs run for a change to them and not for a change
# to anything else here. The file is named from this Makefile's own folder:
# make would otherwise look for it where it was started.
include $(dir $(abspath $(firstword $(MAKEFILE_LIST))))deploy/linux/packages.mk

# VERSION must be given here: its default, git describe, is never a new tag.
release-tag: ## Tag origin/main as a release and push it, which starts release.yml (VERSION=vX.Y.Z[-rc.N])
	@$(if $(filter command line,$(origin VERSION)),,echo "usage: make release-tag VERSION=vX.Y.Z" >&2; exit 1)
	deploy/release/tag.sh $(VERSION)

fixture: ## Render the synthetic test library into data/fixture (needs ffmpeg; see deploy/fixture/fixture.sh)
	deploy/fixture/fixture.sh media

fixture-serve: build ## Run the server on the fixture library at :27588 and create its test accounts
	deploy/fixture/fixture.sh serve

streaming-check: ## Characterize simultaneous streams and bandwidth changes on an owned fictional fixture
	python3 deploy/fixture/streaming.py --output build/streaming/report.json $(STREAMING_ARGS)

test: ## Run Go tests and the web typecheck
	cd server && go test ./...
	cd web && pnpm typecheck

bench: ## Time history, home, search, DVR queries and combining libraries over large fixtures, failing over budget
	cd server && WMM_ACTIVITY_PLAYS=250000 WMM_ACTIVITY_STRICT=1 go test ./internal/activity -run TestHistorySpeed -count=1 -v
	cd server && WMM_HOME_STRICT=1 go test ./internal/api -run 'TestHomeSpeed|TestNewEpisodesSpeed|TestSearchSpeed|TestPersonSpeed|TestPlexHistorySpeed' -count=1 -v
	cd server && WMM_DVR_STRICT=1 go test ./internal/livetv/dvr -run TestDVRSpeed -count=1 -v
	cd server && WMM_LIBRARY_STRICT=1 go test ./internal/library -run TestMoveSpeed -count=1 -v

server-deps: ## Report the server's outdated Go modules, Go version and pinned tools; UPDATE=patch|minor updates them and runs the checks
	server/scripts/update-deps.sh $(UPDATE)

android-verify-metadata: ## Rewrite android/gradle/verification-metadata.xml after an Android library, plugin or Gradle change; review its diff
	android/gradle/update-verification-metadata.sh

agents-check: ## Check that the AGENTS.md files name paths and make targets that exist
	python3 -I deploy/ci/check-agent-docs.py

lint: ## Lint Go and web code
	cd server && go vet ./... && golangci-lint run ./...
	cd web && pnpm lint

docker: ## Build the Docker image for this machine
	docker build -f deploy/Dockerfile --build-arg VERSION=$(VERSION) -t watchmymedia:dev .

docker-smoke: ## Check the built image: ffmpeg's hardware encoders, the entrypoint's groups, the server starts
	deploy/ci/docker-smoke.sh watchmymedia:dev

docker-multiarch: ## Build (without pushing) the linux/amd64 and linux/arm64 images
	docker buildx build -f deploy/Dockerfile --platform linux/amd64,linux/arm64 --build-arg VERSION=$(VERSION) -t watchmymedia:dev .

docker-up: ## Start via docker compose
	docker compose -f deploy/docker-compose.yml up -d --build

clean: ## Remove build outputs
	rm -rf bin dist web/dist server/tmp
	find $(WEB_DIST) -mindepth 1 ! -name .gitkeep -delete

# Releases, the downloads Worker, the site and the brand sources are kept outside the public
# repository; their targets are in Makefile.private where it exists.
-include Makefile.private
