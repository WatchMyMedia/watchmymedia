# Platform spike (not built by CI, not part of the apps)

Throwaway prototypes for questions about iOS and tvOS 27 features, kept on a spike
branch for whoever builds them properly. Nothing here is shipped or tested.

- `App/` (iPhone, bundle `media.watchmy.spike.app`): a recording's Live Activity
  (`Recordings.swift`: now or scheduled with iOS 26's `start:`, stale date at the
  programme's end, ended on the next launch), a download's Live Activity over a
  background `AVAssetDownloadURLSession` with an optional
  `BGContinuedProcessingTask` (`Downloads.swift`), and a probe for the system's
  generated subtitles (`LegibleProbe.swift`). Launch arguments in `SpikeApp.swift`;
  everything logs to `Documents/spike.log`.
- `Widgets/`: the two Live Activities' views, with a stale presentation.
- `TV/` (Apple TV, bundle `media.watchmy.spike.tv`): logs what a user switch keeps
  per user (UserDefaults, the App Group container, a keychain item with and without
  `kSecUseUserIndependentKeychain`, `TVUserManager`). Its entitlements file asks for
  `com.apple.developer.user-management`, which only an ad hoc simulator build can
  carry without the capability on the App ID.
- `Tools/`: `legibleprobe.swift` (a macOS command-line probe: `swiftc -O
  legibleprobe.swift -o legibleprobe`, then `legibleprobe <url> [seconds] [auto]`),
  `streams.py` (signs in to a loopback streaming fixture and prints a direct, VOD,
  event or Live TV URL), `wrap.py` (serves a one-variant multivariant playlist in
  front of a bare media playlist), and `fixture-speech.patch` (makes the streaming
  fixture play a speech file, `WMM_SPIKE_SPEECH=<wav>`, instead of its tone, so there
  is speech to transcribe).

Build for a simulator you made yourself:

```bash
cd apple/Spikes/PlatformSpike && xcodegen generate
xcodebuild -project PlatformSpike.xcodeproj -scheme SpikeApp -destination 'id=<your simulator>' \
  CODE_SIGN_IDENTITY=- CODE_SIGN_STYLE=Manual DEVELOPMENT_TEAM= PROVISIONING_PROFILE_SPECIFIER= build
```

The targets need iOS and tvOS 26 (`AVMediaCharacteristic.machineGenerated`,
scheduled Live Activities); the apps themselves target 18.
