// Wires the sync engine to the app: the saved configuration, when to run, and
// what the settings page shows. The counterpart of the Mac app's
// src/sync/service.ts.
//
// A sync runs at launch, when the app comes back after a minute or more,
// every five minutes while it is open, a few seconds after a local write, and
// once more on the way to the background if a write is still waiting.
import Foundation
import Observation
import SwiftUI
import UIKit

@Observable
final class SyncService {
    enum Status {
        /// Not connected.
        case off
        case idle
        case syncing
        /// The last run failed; `error` says why. The next trigger tries again.
        case failed
    }

    private(set) var status = Status.off
    /// The saved configuration. When `connected` is false it only fills in
    /// the form: this device lacks the keys, or the location moved.
    private(set) var settings: CloudSettings?
    private(set) var connected = false
    private(set) var lastSyncAt: Date?
    private(set) var lastResult: SyncResult?
    private(set) var error: String?
    /// Downloads done and to do in the running sync.
    private(set) var progress: (done: Int, total: Int)?
    /// Rows synced before that are gone from the cloud, too many to delete
    /// here without asking: sync waits until `resolveVanished`.
    private(set) var vanished: Int?
    /// The answer to `vanished`, for the next run only.
    @ObservationIgnored private var vanishedPolicy = VanishedRows.ask
    @ObservationIgnored private let vault: any SecretVault
    @ObservationIgnored private let file: SyncSettingsFile
    @ObservationIgnored private var store: Store?
    @ObservationIgnored private var cloud: Cloud?
    @ObservationIgnored private var running: Task<Void, Never>?
    @ObservationIgnored private var again = false
    /// Tells a run abandoned by `disconnect` from the current one.
    @ObservationIgnored private var runToken = 0
    @ObservationIgnored private var debounce: Task<Void, Never>?
    @ObservationIgnored private var ticker: Task<Void, Never>?
    /// The store revision this service produced itself: not a local edit.
    @ObservationIgnored private var ownRevision = -1
    /// A local write has not been uploaded yet.
    @ObservationIgnored private var pending = false
    @ObservationIgnored private var active = true
    @ObservationIgnored private var backgroundTask = UIBackgroundTaskIdentifier.invalid

    init(vault: any SecretVault = Keychain(), file: SyncSettingsFile = .standard()) {
        self.vault = vault
        self.file = file
    }

    /// Whether a SecretKey is saved, so the form may leave it blank.
    var hasSavedKey: Bool { connected || settings?.moved == true }

    /// A word on what is wrong, for the way in to the settings; nil while
    /// sync is off or working.
    var problem: String? {
        if settings != nil, !connected { return "需要重新连接" }
        return status == .failed ? "同步失败" : nil
    }

    // MARK: Storage

    private static var mediaDir: URL {
        let dir = (try? FileManager.default.url(for: .applicationSupportDirectory, in: .userDomainMask, appropriateFor: nil, create: true))
            ?? FileManager.default.temporaryDirectory
        return dir.appending(path: "media")
    }

    /// Opens the storage of a configuration.
    nonisolated private static func backend(_ settings: CloudSettings, _ secretKey: String) throws -> any CloudBackend {
        #if DEBUG && targetEnvironment(simulator)
            // Trying sync in the simulator without an account: a folder on the
            // Mac stands in for the bucket.
            if let folder = ProcessInfo.processInfo.environment["DN_FAKE_COS_DIR"], !folder.isEmpty {
                return DirectoryBackend(root: URL(fileURLWithPath: folder), prefix: Cloud.normPrefix(settings.prefix))
            }
        #endif
        return try COSBackend(settings: settings, secretKey: secretKey)
    }

    private struct Saved: Sendable {
        var settings: CloudSettings?
        var cloud: Cloud?
        var problem: String?
    }

    /// Reads the saved configuration and its secrets. Settings whose secrets
    /// the Keychain lacks (restored from a backup, say), or whose location
    /// moved, read as "connect again", with the form filled in.
    @concurrent private static func load(_ vault: any SecretVault, _ file: SyncSettingsFile, _ mediaDir: URL) async -> Saved {
        guard let settings = file.load(), settings.provider == "cos" else { return Saved() }
        var saved = Saved(settings: settings)
        if settings.moved { return saved }
        do {
            guard let secret = try vault.get(Keychain.cosSecretKey) else { return saved }
            var key: Data?
            if settings.encrypted {
                key = try vault.get(Keychain.encryptionKey)
                if key == nil { return saved }
            }
            saved.cloud = Cloud(backend: try backend(settings, String(decoding: secret, as: UTF8.self)), key: key, mediaDir: mediaDir)
        } catch {
            saved.problem = error.localizedDescription
        }
        return saved
    }

    // MARK: Starting and stopping

    /// Loads the configuration and starts automatic sync. Call once at launch.
    func start(_ store: Store) {
        guard self.store == nil else { return }
        self.store = store
        if let at = try? store.db.query("SELECT value FROM meta WHERE key = 'last_sync_at'").first.flatMap({ Double($0.string("value")) }) {
            lastSyncAt = Date(timeIntervalSince1970: at / 1000)
        }
        Task {
            let saved = await Self.load(vault, file, Self.mediaDir)
            settings = saved.settings
            cloud = saved.cloud
            connected = saved.cloud != nil
            error = saved.problem
            status = saved.problem != nil ? .failed : connected ? .idle : .off
            if connected {
                schedule()
                await syncNow()
            }
        }
    }

    /// Checks the storage, sets up or verifies encryption, saves the
    /// configuration and runs the first sync. Throws what the form should show.
    func connect(_ setup: CloudSetup) async throws {
        // Keep the saved key when the form leaves it blank: editing other fields,
        // or entering the new password after the location moved.
        let saved = hasSavedKey ? (try? vault.get(Keychain.cosSecretKey)).flatMap { $0 }.map { String(decoding: $0, as: UTF8.self) } : nil
        try keepSampleDataApart(from: Cloud.normPrefix(setup.prefix))
        let connection = try await Cloud.connect(setup, savedSecretKey: saved, backendFor: Self.backend)
        try keepSampleDataApart(from: connection.settings.prefix)
        try vault.set(Keychain.cosSecretKey, Data(connection.secretKey.utf8))
        if let key = connection.key {
            try vault.set(Keychain.encryptionKey, key)
        } else {
            vault.delete(Keychain.encryptionKey)
        }
        try file.save(connection.settings)
        cloud = Cloud(backend: connection.backend, key: connection.key, mediaDir: Self.mediaDir)
        settings = connection.settings
        connected = true
        status = .idle
        error = nil
        schedule()
        await syncNow()
    }

    /// The simulator's made-up notebook must never merge into a real one: its
    /// journal has the ids of the real days and would replace them. This app
    /// cannot see where the real notebook syncs (on the Mac, the dev app reads
    /// the release app's settings), so such a database only goes to a
    /// location named as a dev or test one.
    private func keepSampleDataApart(from prefix: String) throws {
        guard store?.holdsSampleData == true else { return }
        let name = prefix.lowercased()
        guard name.contains("dev") || name.contains("test") else {
            throw CloudError.message("示例数据只能同步到开发位置：路径前缀要带 dev 或 test")
        }
    }

    /// Stops syncing and forgets the credentials. Remote data stays.
    func disconnect() {
        vault.delete(Keychain.cosSecretKey)
        vault.delete(Keychain.encryptionKey)
        file.remove()
        // A run in flight is abandoned: it finds the connection gone and
        // reports nothing.
        running?.cancel()
        running = nil
        runToken += 1
        debounce?.cancel()
        ticker?.cancel()
        cloud = nil
        settings = nil
        connected = false
        status = .off
        error = nil
        lastResult = nil
        progress = nil
        pending = false
        vanished = nil
    }

    /// Settles rows gone from the cloud: delete them on this device too, or
    /// keep them and upload them again.
    func resolveVanished(deleteHere: Bool) async {
        guard vanished != nil else { return }
        vanished = nil
        vanishedPolicy = deleteHere ? .delete : .keep
        await syncNow()
    }

    // MARK: Running

    /// Runs a sync now; a call during a run schedules one more afterwards.
    func syncNow() async {
        if let running {
            again = true
            await running.value
            return
        }
        runToken += 1
        let token = runToken
        let task = Task {
            repeat {
                again = false
                await syncOnce()
            } while again && token == runToken
            if token == runToken { running = nil }
        }
        running = task
        await task.value
    }

    private func syncOnce() async {
        guard let cloud, let settings, let store else { return }
        // A note being written goes into the database first: the merge then
        // sees it as a local edit, and a change to the same note from another
        // device ends in a conflict copy instead of one side vanishing.
        let before = store.revision
        store.saveOpenEditors()
        if store.revision != before { ownRevision = store.revision }
        pending = false
        status = .syncing
        error = nil
        progress = nil
        var options = SyncOptions(remoteId: settings.remoteId)
        options.vanished = vanishedPolicy
        vanishedPolicy = .ask
        options.onProgress = { [weak self] done, total in self?.progress = (done, total) }
        var outcome: Result<SyncResult, any Error>
        do {
            outcome = .success(try await SyncEngine.run(db: store.db, remote: cloud, options: options))
        } catch {
            outcome = .failure(error)
        }
        // Disconnected or reconnected meanwhile: this run's news is stale.
        guard self.cloud === cloud else { return }
        progress = nil
        switch outcome {
        case .success(let result):
            status = .idle
            vanished = nil
            lastSyncAt = .now
            lastResult = result
            if result.pulled > 0 || result.deleted > 0 || result.conflicts > 0 {
                // Our own refresh is not a local edit to sync.
                ownRevision = store.revision + 1
                store.reloadAfterSync()
            }
        case .failure(CloudError.moved(let to)):
            // The password was changed on another device: stop, and ask for
            // the new one at the new location.
            var next = settings
            next.prefix = to
            next.moved = true
            try? file.save(next)
            self.settings = next
            self.cloud = nil
            connected = false
            status = .off
            ticker?.cancel()
        case .failure(let failure as VanishedError):
            pending = true
            status = .failed
            vanished = failure.count
            error = failure.localizedDescription
        case .failure(let failure):
            pending = true
            status = .failed
            error = failure.localizedDescription
        }
    }

    // MARK: Triggers

    private func schedule() {
        ticker?.cancel()
        ticker = Task { [weak self] in
            while !Task.isCancelled {
                try? await Task.sleep(for: .seconds(300))
                guard let self, !Task.isCancelled else { return }
                if active, running == nil { await syncNow() }
            }
        }
    }

    /// Call when the store's revision changes: syncs shortly after local
    /// edits settle.
    func storeChanged(_ revision: Int) {
        guard connected, revision != ownRevision else { return }
        pending = true
        debounce?.cancel()
        debounce = Task { [weak self] in
            try? await Task.sleep(for: .seconds(4))
            guard !Task.isCancelled else { return }
            await self?.syncNow()
        }
    }

    func sceneChanged(_ phase: ScenePhase) {
        switch phase {
        case .active:
            active = true
            guard connected, running == nil else { return }
            if lastSyncAt.map({ Date.now.timeIntervalSince($0) > 60 }) ?? true { Task { await syncNow() } }
        case .background:
            active = false
            if connected, pending { flushInBackground() }
        default:
            break
        }
    }

    /// Uploads what was just written before the app is suspended.
    private func flushInBackground() {
        guard backgroundTask == .invalid else { return }
        debounce?.cancel()
        backgroundTask = UIApplication.shared.beginBackgroundTask(withName: "sync") { [weak self] in self?.endBackgroundTask() }
        Task {
            await syncNow()
            endBackgroundTask()
        }
    }

    private func endBackgroundTask() {
        guard backgroundTask != .invalid else { return }
        UIApplication.shared.endBackgroundTask(backgroundTask)
        backgroundTask = .invalid
    }
}
