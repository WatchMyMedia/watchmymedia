import Foundation
import IOKit.ps
import IOKit.pwr_mgt

/// Keeps the Mac from idle-sleeping while held, with an IOPM assertion that
/// lets the display sleep. The server holds it while anything plays; a
/// worker while it converts and is plugged in.
@MainActor
final class SleepGuard {
    private let reason: String
    private var assertion: IOPMAssertionID = 0

    init(reason: String) {
        self.reason = reason
    }

    var isHeld: Bool { assertion != 0 }

    func hold(_ on: Bool) {
        if on, assertion == 0 {
            var id: IOPMAssertionID = 0
            let ok = IOPMAssertionCreateWithName(
                kIOPMAssertionTypePreventUserIdleSystemSleep as CFString,
                IOPMAssertionLevel(kIOPMAssertionLevelOn),
                reason as CFString,
                &id)
            if ok == kIOReturnSuccess {
                assertion = id
            }
        } else if !on, assertion != 0 {
            IOPMAssertionRelease(assertion)
            assertion = 0
        }
    }
}

/// Whether the Mac runs on its power adapter, and a call each time that
/// changes, from the power sources' own notification.
@MainActor
final class PowerSource {
    private var source: CFRunLoopSource?
    private var changed: (@MainActor () -> Void)?

    /// True on a Mac with no battery, too.
    static var onAdapter: Bool {
        let info = IOPSCopyPowerSourcesInfo().takeRetainedValue()
        guard let type = IOPSGetProvidingPowerSourceType(info)?.takeUnretainedValue() as String? else { return true }
        return type == kIOPMACPowerKey
    }

    func watch(_ changed: @escaping @MainActor () -> Void) {
        guard source == nil else { return }
        self.changed = changed
        let context = Unmanaged.passUnretained(self).toOpaque()
        guard let made = IOPSNotificationCreateRunLoopSource({ context in
            guard let context else { return }
            let power = Unmanaged<PowerSource>.fromOpaque(context).takeUnretainedValue()
            MainActor.assumeIsolated { power.changed?() }
        }, context)?.takeRetainedValue() else { return }
        source = made
        CFRunLoopAddSource(CFRunLoopGetMain(), made, .defaultMode)
    }

    func stop() {
        if let source {
            CFRunLoopRemoveSource(CFRunLoopGetMain(), source, .defaultMode)
        }
        source = nil
        changed = nil
    }
}
