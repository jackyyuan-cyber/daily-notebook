// 同步: connect a COS bucket, then its status. Reached from the search page.
import SwiftUI

/// The row on the search page that opens the sync settings.
struct SyncEntryRow: View {
    @Environment(SyncService.self) private var sync

    private var state: String {
        if !sync.connected { return sync.settings == nil ? "未开启" : "需要重新连接" }
        switch sync.status {
        case .syncing: return "同步中"
        case .failed: return "同步失败"
        default: return sync.lastSyncAt.map(Day.stamp) ?? ""
        }
    }

    var body: some View {
        NavigationLink {
            SyncSettingsView()
        } label: {
            HStack(spacing: 12) {
                IconTile(symbol: "icloud")
                Text("同步").font(.ui(17)).foregroundStyle(Color.label1)
                Spacer(minLength: 8)
                Text(state).font(.ui(15)).foregroundStyle(Color.label2).monospacedDigit()
                Image(systemName: "chevron.right").font(.ui(13, .semibold)).foregroundStyle(Color.label3)
            }
            .rowCard()
        }
        .buttonStyle(.plain)
    }
}

struct SyncSettingsView: View {
    @Environment(SyncService.self) private var sync
    @State private var editing = false
    @State private var confirmingDisconnect = false
    @State private var confirmingVanished = false

    var body: some View {
        WarmScreen {
            if sync.connected, !editing, let settings = sync.settings {
                connected(settings)
            } else {
                SyncForm(cancel: sync.connected ? { editing = false } : nil) { editing = false }
            }
        }
        .navigationTitle("同步")
        .environment(\.hue, .misc)
    }

    @ViewBuilder
    private func connected(_ settings: CloudSettings) -> some View {
        row("腾讯云 COS", settings.bucket, symbol: "icloud")
        row("路径", Cloud.displayPrefix(settings.prefix), symbol: "folder")
        row("端到端加密", settings.encrypted ? "已开启" : "未开启", symbol: settings.encrypted ? "lock" : "lock.open")
        row("上次同步", lastSync, symbol: "arrow.triangle.2.circlepath")
        if let count = sync.vanished {
            Text("云端少了 \(count) 条内容：可能在另一台设备上永久删除了，也可能云端的文件被清掉了。这台设备上的还在，同步暂停到你决定。")
                .font(.ui(13)).foregroundStyle(Color.label1).padding(.horizontal, 6).padding(.top, 4)
            HStack(spacing: 8) {
                Button("保留并重新上传") { Task { await sync.resolveVanished(deleteHere: false) } }.buttonStyle(SyncButton(primary: true))
                Button("这里也删除") { confirmingVanished = true }.buttonStyle(SyncButton(primary: false))
            }
            .padding(.top, 4)
            .confirmationDialog("在这台设备上删除这 \(count) 条？", isPresented: $confirmingVanished, titleVisibility: .visible) {
                Button("删除", role: .destructive) { Task { await sync.resolveVanished(deleteHere: true) } }
            }
        } else if let error = sync.error {
            Text(error).font(.ui(13)).foregroundStyle(Color.label1).padding(.horizontal, 6).padding(.top, 4)
        } else if let conflicts = sync.lastResult?.conflicts, conflicts > 0 {
            Text("\(conflicts) 条两边都改过，较旧的笔记已另存为冲突副本")
                .font(.ui(13)).foregroundStyle(Color.label2).padding(.horizontal, 6).padding(.top, 4)
        }

        HStack(spacing: 8) {
            Button("修改") { editing = true }.buttonStyle(SyncButton(primary: false))
            Button("立即同步") { Task { await sync.syncNow() } }
                .buttonStyle(SyncButton(primary: true))
                .disabled(sync.status == .syncing)
        }
        .padding(.top, 12)
        Button("断开连接") { confirmingDisconnect = true }
            .font(.ui(15))
            .foregroundStyle(Color.label2)
            .frame(maxWidth: .infinity, minHeight: 44)
            .confirmationDialog("断开后这台设备不再同步，云端数据保留", isPresented: $confirmingDisconnect, titleVisibility: .visible) {
                Button("断开连接", role: .destructive) { sync.disconnect() }
            }
    }

    private var lastSync: String {
        switch sync.status {
        case .syncing: sync.progress.map { "同步中 \($0.done)/\($0.total)" } ?? "同步中"
        case .failed: "失败"
        default: sync.lastSyncAt.map(Day.stamp) ?? "还没有"
        }
    }

    private func row(_ title: String, _ value: String, symbol: String) -> some View {
        HStack(spacing: 12) {
            IconTile(symbol: symbol)
            Text(title).font(.ui(17)).foregroundStyle(Color.label1)
            Spacer(minLength: 8)
            Text(value).font(.ui(15)).foregroundStyle(Color.label2).monospacedDigit().lineLimit(1).truncationMode(.middle)
        }
        .rowCard()
    }
}

/// The capsule buttons under the status and the form.
private struct SyncButton: ButtonStyle {
    @Environment(\.hue) private var hue
    @Environment(\.isEnabled) private var enabled
    let primary: Bool

    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .font(.ui(17, .medium))
            .foregroundStyle(primary ? Color.onInk : Color.label1)
            .frame(maxWidth: .infinity, minHeight: 48)
            .background(primary ? AnyShapeStyle(hue.ink) : AnyShapeStyle(Color.rowFill), in: Capsule())
            .opacity(!enabled ? 0.45 : configuration.isPressed ? 0.7 : 1)
    }
}

/// The fields the Mac app's sync settings ask for.
private struct SyncForm: View {
    /// (code, name), as offered on the Mac.
    private static let regions = [
        ("ap-beijing", "北京"), ("ap-shanghai", "上海"), ("ap-guangzhou", "广州"), ("ap-chengdu", "成都"), ("ap-chongqing", "重庆"),
        ("ap-nanjing", "南京"), ("ap-hongkong", "中国香港"), ("ap-singapore", "新加坡"), ("ap-tokyo", "东京"), ("na-siliconvalley", "硅谷"),
    ]
    /// Debug builds default to their own location, away from the real notebook's.
    #if DEBUG
        private static let defaultPrefix = "daily-notebook-dev"
    #else
        private static let defaultPrefix = "daily-notebook"
    #endif

    @Environment(SyncService.self) private var sync
    var cancel: (() -> Void)?
    let done: () -> Void

    @State private var bucket = ""
    @State private var region = "ap-shanghai"
    @State private var secretId = ""
    @State private var secretKey = ""
    @State private var prefix = SyncForm.defaultPrefix
    @State private var passphrase = ""
    @State private var busy = false
    @State private var error: String?
    @State private var loaded = false

    private var saved: CloudSettings? { sync.settings }

    var body: some View {
        if let saved, saved.moved {
            notice("加密密码已在另一台设备上修改，数据迁到了「\(Cloud.displayPrefix(saved.prefix))」。输入新密码重新连接，本机的改动会合并上传")
        } else if saved != nil, !sync.connected {
            notice("这台设备的钥匙串里没有密钥。重新输入 SecretKey\(saved?.encrypted == true ? " 和加密密码" : "")即可，不会重新上传或删除数据")
        }

        field("存储桶（含 APPID）") {
            TextField("notes-1250000000", text: $bucket).keyboardType(.asciiCapable)
        }
        field("地域") {
            Picker("地域", selection: $region) {
                ForEach(Self.regions, id: \.0) { Text("\($0.1) · \($0.0)").tag($0.0) }
                if !Self.regions.contains(where: { $0.0 == region }) { Text(region).tag(region) }
            }
            .labelsHidden()
            .tint(Color.label1)
            .frame(maxWidth: .infinity, alignment: .leading)
            .padding(.leading, -12)
        }
        field("SecretId") {
            TextField("", text: $secretId).keyboardType(.asciiCapable)
        }
        field("SecretKey") {
            SecureField(sync.hasSavedKey ? "已保存，留空则不修改" : "", text: $secretKey)
        }
        field("路径前缀") {
            TextField("", text: $prefix).keyboardType(.asciiCapable)
        }
        field("加密密码") {
            SecureField(saved?.encrypted == true ? "云端已加密，输入密码" : "留空则不加密", text: $passphrase)
        }
        Text("SecretKey 只存在这台设备的钥匙串里。数据在本机加密后再上传，忘记加密密码将无法恢复云端数据")
            .font(.ui(13)).foregroundStyle(Color.label2).padding(.horizontal, 6).padding(.top, 4)

        if let error {
            Text(error).font(.ui(15)).foregroundStyle(Color.label1).padding(.horizontal, 6).padding(.top, 8)
        }
        HStack(spacing: 8) {
            if let cancel { Button("取消", action: cancel).buttonStyle(SyncButton(primary: false)) }
            Button(busy ? "连接中" : "连接") { submit() }
                .buttonStyle(SyncButton(primary: true))
                .disabled(busy)
        }
        .padding(.top, 12)
        .onAppear {
            guard !loaded else { return }
            loaded = true
            if let saved {
                (bucket, region, secretId, prefix) = (saved.bucket, saved.region, saved.secretId, Cloud.displayPrefix(saved.prefix))
                if saved.prefix.isEmpty { prefix = "" }
            }
        }
    }

    private func submit() {
        busy = true
        error = nil
        let setup = CloudSetup(bucket: bucket, region: region, prefix: prefix, secretId: secretId, secretKey: secretKey, passphrase: passphrase)
        Task {
            do {
                try await sync.connect(setup)
                (secretKey, passphrase) = ("", "")
                done()
            } catch {
                self.error = error.localizedDescription
            }
            busy = false
        }
    }

    private func notice(_ text: String) -> some View {
        HStack(alignment: .firstTextBaseline, spacing: 8) {
            Image(systemName: "exclamationmark.triangle").font(.ui(15))
            Text(text).font(.ui(15))
        }
        .foregroundStyle(Color.label1)
        .rowCard()
    }

    private func field<Content: View>(_ label: String, @ViewBuilder content: () -> Content) -> some View {
        VStack(alignment: .leading, spacing: 2) {
            Text(label).font(.ui(13)).foregroundStyle(Color.label2)
            content()
                .font(.ui(17))
                .textInputAutocapitalization(.never)
                .autocorrectionDisabled()
                .frame(minHeight: 28)
        }
        .rowCard()
    }
}
