// 设置: sync, the data pages (最近删除, 导出) and what the app does with
// what is written in it. Opened from the search page.
import SwiftUI

/// The row on the search page that opens 设置, with sync's state when it
/// needs attention.
struct SettingsEntryRow: View {
    @Environment(SyncService.self) private var sync

    var body: some View {
        NavigationLink {
            SettingsView()
        } label: {
            HStack(spacing: 12) {
                IconTile(symbol: "gearshape")
                Text("设置").font(.ui(17)).foregroundStyle(Color.label1)
                Spacer(minLength: 8)
                if let problem = sync.problem {
                    Text(problem).font(.ui(15)).foregroundStyle(Color.warmRed)
                }
                Image(systemName: "chevron.right").font(.ui(13, .semibold)).foregroundStyle(Color.label3)
            }
            .rowCard()
        }
        .buttonStyle(.plain)
    }
}

struct SettingsView: View {
    var body: some View {
        WarmScreen {
            SyncEntryRow()
            PanelLabel("数据")
            TrashEntryRow()
            ExportRow()
            PanelLabel("关于")
            NavigationLink {
                PrivacyPage()
            } label: {
                SettingsRow(symbol: "hand.raised", title: "隐私", value: nil)
            }
            .buttonStyle(.plain)
            SettingsRow(symbol: "info.circle", title: "版本", value: Self.version, chevron: false)
        }
        .navigationTitle("设置")
    }

    private static var version: String {
        let info = Bundle.main.infoDictionary ?? [:]
        let short = info["CFBundleShortVersionString"] as? String ?? ""
        let build = info["CFBundleVersion"] as? String ?? ""
        return build.isEmpty ? short : "\(short) (\(build))"
    }
}

struct SettingsRow: View {
    let symbol: String
    let title: String
    let value: String?
    var chevron = true

    var body: some View {
        HStack(spacing: 12) {
            IconTile(symbol: symbol)
            Text(title).font(.ui(17)).foregroundStyle(Color.label1)
            Spacer(minLength: 8)
            if let value { Text(value).font(.ui(15)).foregroundStyle(Color.label2).monospacedDigit() }
            if chevron { Image(systemName: "chevron.right").font(.ui(13, .semibold)).foregroundStyle(Color.label3) }
        }
        .rowCard()
    }
}

/// What happens to what is written here, in a few lines.
struct PrivacyPage: View {
    private static let points: [(String, String)] = [
        ("iphone", "笔记、日记、待办和账目都存在这台设备上，由系统的数据保护加密。"),
        ("icloud", "开启同步后，数据只上传到你自己填写的对象存储。设了加密密码的话，上传前会在本机加密，存储服务商也看不到内容。"),
        ("chart.bar.xaxis", "不收集使用数据，没有统计、广告或第三方追踪。"),
        ("square.and.arrow.up", "可以随时导出全部数据；删除应用会删除本机上的全部内容。"),
    ]

    var body: some View {
        WarmScreen {
            ForEach(Self.points, id: \.1) { symbol, text in
                HStack(alignment: .top, spacing: 12) {
                    IconTile(symbol: symbol)
                    Text(text).font(.ui(15)).foregroundStyle(Color.label1).fixedSize(horizontal: false, vertical: true)
                        .padding(.top, 8)
                }
                .rowCard()
            }
        }
        .navigationTitle("隐私")
    }
}
