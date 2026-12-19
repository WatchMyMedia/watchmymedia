import Foundation
import Security

/// Where the key the server made for this Mac is kept.
protocol WorkerKeyStore {
    func read() throws -> String?
    func save(_ key: String) throws
    func delete() throws
}

/// The key in the login Keychain, as a generic password only this app reads.
struct KeychainWorkerKeys: WorkerKeyStore {
    var service = "media.watchmy.WatchMyMedia.worker"
    var account = "key"

    struct Failure: Error, Equatable {
        let status: OSStatus
    }

    private var query: [String: Any] {
        [kSecClass as String: kSecClassGenericPassword,
         kSecAttrService as String: service,
         kSecAttrAccount as String: account]
    }

    func read() throws -> String? {
        var q = query
        q[kSecReturnData as String] = true
        q[kSecMatchLimit as String] = kSecMatchLimitOne
        var item: CFTypeRef?
        let status = SecItemCopyMatching(q as CFDictionary, &item)
        if status == errSecItemNotFound { return nil }
        guard status == errSecSuccess, let data = item as? Data else { throw Failure(status: status) }
        return String(data: data, encoding: .utf8)
    }

    func save(_ key: String) throws {
        let data = Data(key.utf8)
        let updated = SecItemUpdate(query as CFDictionary, [kSecValueData as String: data] as CFDictionary)
        if updated == errSecSuccess { return }
        guard updated == errSecItemNotFound else { throw Failure(status: updated) }
        var add = query
        add[kSecValueData as String] = data
        add[kSecAttrLabel as String] = "WatchMyMedia worker key"
        // Only on this Mac, and only once someone has logged in.
        add[kSecAttrAccessible as String] = kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly
        let status = SecItemAdd(add as CFDictionary, nil)
        guard status == errSecSuccess else { throw Failure(status: status) }
    }

    func delete() throws {
        let status = SecItemDelete(query as CFDictionary)
        guard status == errSecSuccess || status == errSecItemNotFound else { throw Failure(status: status) }
    }
}

/// The worker program writes the key it was given on approval to
/// `<worker dir>/key` (mode 0600). The app moves it to the Keychain and
/// deletes the file, and gives the key back to the program in
/// WATCHMYMEDIA_WORKER_KEY on later starts.
enum WorkerKeyHandoff {
    static func keyFile(in folder: URL) -> URL {
        folder.appendingPathComponent("key")
    }

    /// Moves a key file into the store. True when there was one. The file
    /// goes only once the store holds the same key.
    @discardableResult
    static func adopt(from folder: URL, into store: WorkerKeyStore) throws -> Bool {
        let file = keyFile(in: folder)
        guard let data = try? Data(contentsOf: file) else { return false }
        let key = String(decoding: data, as: UTF8.self).trimmingCharacters(in: .whitespacesAndNewlines)
        if !key.isEmpty {
            try store.save(key)
            guard try store.read() == key else { throw KeychainWorkerKeys.Failure(status: errSecDecode) }
        }
        try FileManager.default.removeItem(at: file)
        return !key.isEmpty
    }
}
