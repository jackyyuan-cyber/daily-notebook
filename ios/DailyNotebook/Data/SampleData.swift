// Records for the simulator, so every screen has something to show. Written
// only into an empty database of a debug build; a real device starts empty.
#if DEBUG
    import Foundation

    enum SampleData {
        static func fillIfEmpty(_ store: Store) {
            let db = store.db
            let count = (try? db.query("SELECT (SELECT COUNT(*) FROM notes) + (SELECT COUNT(*) FROM todos) + (SELECT COUNT(*) FROM transactions) AS n"))?.first?.int("n")
            guard count == 0 else { return }
            try? db.transaction {
                // Marked, so sync keeps it out of a real notebook (Store.holdsSampleData).
                try db.execute("INSERT OR REPLACE INTO meta(key, value) VALUES ('sample_data', '1')")
                try journal(db)
                try notes(db)
                try todos(db)
                try ledger(db)
            }
        }

        private static let today = Day.today()
        private static let now = Int64(Day.millis())
        /// A moment on `day`. One later today than the clock is pulled back to
        /// just before now, in the same order: sync goes by `updated_at`, and
        /// a row stamped ahead of the clock would win over edits made after it.
        private static func ms(_ day: String, _ hour: Int = 12, _ minute: Int = 0) -> Int64 {
            let start = Int64(Day.millis(Day.date(day)))
            let at = start + Int64((hour * 60 + minute) * 60_000)
            return at <= now ? at : now - max(0, start + 86_400_000 - at) / 1000
        }

        // MARK: Journal

        private static let lines = [
            "把同步的时间戳问题定位到了：休眠后第一次同步用的是本地时钟。",
            "界面整个过了一遍，删掉一半说明文字，反而清楚了。",
            "交了房租。东京的机票再等等，周末看价格。",
            "和爸妈视频，妈妈说腰好多了。",
            "读完《置身事内》第二章，财政分权那段要再看一遍。",
            "跑了 5 公里，膝盖没有不舒服。",
            "周会上把 iOS 排期定了，先做记录这条线。",
            "晚饭做了番茄牛腩，比上次好。",
        ]

        private static func journal(_ db: Database) throws {
            // Days ago with nothing written, and days with a lot.
            let skipped: Set<Int> = [7, 13, 14, 20, 26, 29]
            let long: Set<Int> = [2, 5, 9, 16, 23]
            for ago in 1...33 where !skipped.contains(ago) {
                let day = Day.add(today, days: -ago)
                var text = ["09:10 " + lines[ago % lines.count], "21:30 " + lines[(ago + 3) % lines.count]]
                if long.contains(ago) { text += lines.map { "22:05 " + $0 } }
                try write(db, day: day, lines: text)
            }
            try write(
                db, day: today,
                lines: ["08:47 地铁上把《置身事内》第三章读完了，土地财政那段终于串起来了", "12:40 午饭和阿哲聊 iOS 端：先做记录，再做整理"])
        }

        private static func write(_ db: Database, day: String, lines: [String]) throws {
            let doc = Doc.encode(["type": "doc", "content": lines.map(Doc.paragraph)])
            try db.execute(
                "INSERT INTO notes(id, kind, journal_date, content, plain, created_at, updated_at) VALUES (?, 'journal', ?, ?, ?, ?, ?)",
                [.text("j-\(day)"), .text(day), .text(doc), .text(lines.joined(separator: "\n")), .int(ms(day, 9)), .int(ms(day, 21, 30))])
        }

        // MARK: Notes

        private static func text(_ s: String) -> [Doc.Node] { [["type": "text", "text": s]] }
        private static func heading(_ s: String) -> Doc.Node { ["type": "heading", "attrs": ["level": 2], "content": text(s)] }
        private static func tasks(_ items: [(String, Bool)]) -> Doc.Node {
            [
                "type": "taskList",
                "content": items.map { ["type": "taskItem", "attrs": ["checked": $0.1], "content": [Doc.paragraph($0.0)]] as Doc.Node },
            ]
        }

        private static func notes(_ db: Database) throws {
            let folders = [("f-work", "工作"), ("f-study", "学习"), ("f-life", "生活"), ("f-trip", "旅行")]
            for (i, f) in folders.enumerated() {
                try db.execute(
                    "INSERT INTO folders(id, name, sort, created_at, updated_at) VALUES (?, ?, ?, ?, ?)",
                    [.text(f.0), .text(f.1), .int(Int64(i)), .int(ms(today)), .int(ms(today))])
            }
            let code = "struct Entry: Identifiable {\n  let id: UUID\n  var day: Date\n  var text: String\n}"
            let plan: [Doc.Node] = [
                Doc.paragraph("先做记录，再做整理。手机上最常做的三件事：记一笔、往今天的日记里加一句、看待办。"),
                Doc.paragraph("#swift #ios"),
                heading("第一版范围"),
                tasks([("读写现有的 SQLite 库", true), ("同步引擎移植到 Swift", false), ("编辑器：先支持 Markdown 子集", false)]),
                ["type": "codeBlock", "attrs": ["language": "swift"], "content": text(code)],
                heading("先不做"),
                Doc.paragraph("事项预算、分享为网页、HTML 块，等记录这条线顺了再说。"),
            ]
            try note(db, "iOS 端方案", plan, folder: "f-work", tags: "swift ios", pinned: true, ago: 0, hour: 21, minute: 8)
            let trip: [Doc.Node] = [
                Doc.paragraph("12/19 出发，成田进羽田出。酒店订在上野，离车站五分钟。"),
                Doc.paragraph("#旅行"),
                heading("要订的"),
                tasks([("机票", false), ("上野的酒店", true), ("西瓜卡充值", false)]),
            ]
            try note(db, "东京行程", trip, folder: "f-trip", tags: "旅行", pinned: true, ago: 2, hour: 22, minute: 40)
            let plain: [(String, String, String, String, Int)] = [
                ("周会纪要 12-01", "同步时间戳漂移、分享页样式、iOS 排期。#周会", "f-work", "周会", 4),
                ("SwiftUI 导航笔记", "NavigationSplitView 在 iPhone 上会折叠成一个栈。#swift", "f-study", "swift", 5),
                ("同步引擎设计", "以修改时间为准，冲突时保留两份。每条记录一个对象，没有共享索引。", "f-work", "", 6),
                ("《置身事内》摘记", "地方政府的钱从哪里来，花到哪里去。#读书", "f-study", "读书", 8),
                ("周末采购清单", "牛腩、番茄、洋葱、燕麦奶、洗衣液。", "f-life", "", 9),
                ("周会纪要 11-24", "速记浮窗上线，MCP 工具补到 32 个。#周会", "f-work", "周会", 11),
                ("分享服务器部署", "Caddy 反代，令牌只存 SHA-256。", "f-work", "", 14),
                ("写作的几个想法", "少写形容词；一段只说一件事。#灵感", "f-life", "灵感", 17),
            ]
            for n in plain {
                try note(db, n.0, [Doc.paragraph(n.1)], folder: n.2, tags: n.3, pinned: false, ago: n.4, hour: 20, minute: 15)
            }
        }

        private static func note(_ db: Database, _ title: String, _ blocks: [Doc.Node], folder: String, tags: String, pinned: Bool, ago: Int, hour: Int, minute: Int) throws {
            let doc: Doc.Node = ["type": "doc", "content": blocks]
            let at = ms(Day.add(today, days: -ago), hour, minute)
            try db.execute(
                "INSERT INTO notes(id, kind, title, content, plain, tags, folder_id, pinned, created_at, updated_at) VALUES (?, 'note', ?, ?, ?, ?, ?, ?, ?, ?)",
                [.text(newID()), .text(title), .text(Doc.encode(doc)), .text(Doc.text(doc)), .text(tags), .text(folder), .int(pinned ? 1 : 0), .int(at), .int(at)])
        }

        // MARK: Todos

        private static func todos(_ db: Database) throws {
            let items: [(String, Int, Int, Bool)] = [
                ("预约牙医", -3, 0, false),
                ("修复同步时间戳漂移", 0, 2, false),
                ("交 12 月房租", 0, 0, true),
                ("给妈妈回电话", 0, 0, false),
                ("买周末去苏州的车票", 0, 1, false),
                ("订东京机票", 3, 1, false),
                ("年度体检", 6, 0, false),
                ("整理 11 月账单", 9, 0, false),
            ]
            for (i, t) in items.enumerated() {
                let at = ms(today, 8, i)
                try db.execute(
                    "INSERT INTO todos(id, title, done, due_date, priority, completed_at, sort, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)",
                    [
                        .text(newID()), .text(t.0), .int(t.3 ? 1 : 0), .text(Day.add(today, days: t.1)), .int(Int64(t.2)),
                        t.3 ? .int(at + 60_000) : .null, .int(at), .int(at), .int(at),
                    ])
            }
        }

        // MARK: Ledger

        private static func ledger(_ db: Database) throws {
            func add(_ day: String, _ category: String, _ note: String, _ yuan: Double, income: Bool = false, hour: Int = 12) throws {
                try db.execute(
                    "INSERT INTO transactions(id, type, amount, category, note, date, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)",
                    [
                        .text(newID()), .text(income ? "income" : "expense"), .int(Int64((yuan * 100).rounded())), .text(category), .text(note),
                        .text(day), .int(ms(day, hour)), .int(ms(day, hour)),
                    ])
            }
            let everyday: [(String, String, Double, Int)] = [
                ("lunch", "午餐", 28, 12), ("metro", "地铁", 8, 8), ("grocery", "盒马", 132.4, 19), ("dinner", "晚餐", 156, 19),
                ("movie", "电影", 90, 15), ("drink", "咖啡", 26, 10), ("daily", "日用品", 64.5, 20), ("taxi", "打车", 41.8, 22),
            ]
            // The two months before this one in full, this one up to today.
            for back in 0...2 {
                let month = Day.add(month: Day.month(today), -back)
                let last = back == 0 ? Day.dayNumber(today) : Day.days(in: month)
                try add("\(month)-01", "rent", "房租", 3800, hour: 9)
                if last >= 10 { try add("\(month)-10", "salary", "工资", 18500, income: true, hour: 10) }
                for day in 1...last {
                    let date = String(format: "%@-%02d", month, day)
                    for k in 0..<(1 + (day + back) % 3) {
                        let e = everyday[(day * 3 + k * 5 + back) % everyday.count]
                        try add(date, e.0, e.1, e.2, hour: e.3)
                    }
                }
            }
        }
    }
#endif
