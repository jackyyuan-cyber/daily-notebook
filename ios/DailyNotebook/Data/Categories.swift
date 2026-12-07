// Ledger categories, the same keys as the Mac app
// (internal/categories/categories.json): a group (餐饮) and its subcategories
// (午餐). A record stores one key, a group's or a sub's.
import Foundation

struct Category: Identifiable, Hashable {
    let key: String
    let label: String
    let symbol: String
    /// Key of its group; its own key for a group.
    let group: String
    let income: Bool
    var id: String { key }
    var isGroup: Bool { key == group }
}

enum Categories {
    // key, label, SF Symbol, then "key label" pairs of its subcategories.
    private static let expenseTable: [(String, String, String, String)] = [
        ("food", "餐饮", "fork.knife", "breakfast 早餐,lunch 午餐,dinner 晚餐,latenight 夜宵,takeout 外卖,feast 聚餐,snack 零食,drink 饮品咖啡,fruit 水果,grocery 买菜,alcohol 酒水"),
        ("transport", "交通", "tram", "metro 公交地铁,taxi 打车,bike 共享单车,fuel 加油充电,parking 停车,toll 过路费,train 火车高铁,flight 机票,carcare 车辆保养"),
        ("shopping", "购物", "bag", "clothes 服饰鞋包,daily 日用品,digital 数码电器,homegoods 家居家纺,accessory 饰品配件,outdoor 运动户外"),
        ("housing", "居住", "house", "rent 房租,mortgage 房贷,property 物业费,utilities 水电燃气,repair 维修,cleaning 家政保洁,renovation 装修"),
        ("phone", "通讯", "iphone", "mobile 话费,broadband 宽带,software 软件订阅,cloud 云存储"),
        ("fun", "娱乐", "popcorn", "movie 电影演出,game 游戏,vip 影音会员,sports 运动健身,bar KTV酒吧,party 聚会,hobby 兴趣爱好"),
        ("travel", "旅行", "suitcase", "hotel 酒店住宿,ticket 景点门票,tour 跟团游,visa 签证证件,souvenir 纪念品"),
        ("health", "医疗", "cross.case", "clinic 挂号门诊,medicine 药品,hospital 住院,checkup 体检,dental 牙科,supplement 保健品,glasses 眼镜"),
        ("learning", "学习", "graduationcap", "books 书籍,course 课程培训,exam 考试报名,tuition 学费,stationery 文具"),
        ("care", "个护", "comb", "haircut 理发,beauty 美妆护肤,salon 美容美甲,spa 洗浴按摩"),
        ("kids", "育儿", "figure.and.child.holdinghands", "formula 奶粉辅食,diaper 尿布用品,toys 玩具,kidclothes 童装,kidclass 早教兴趣,childcare 托育学费"),
        ("pet", "宠物", "pawprint", "petfood 宠物食品,petgoods 宠物用品,petvet 宠物医疗,petgroom 洗护美容"),
        ("gift", "人情", "gift", "present 送礼,redpacket 红包礼金,treat 请客,parents 孝敬长辈,charity 慈善捐赠"),
        ("finance", "金融", "building.columns", "insurance 保险,interest 贷款利息,fee 手续费,tax 税费,fine 罚款"),
        ("other", "其他", "ellipsis", ""),
    ]

    private static let incomeTable: [(String, String, String, String)] = [
        ("work", "工作", "briefcase", "salary 工资,bonus 奖金,overtime 加班费,allowance 补贴,reimburse 报销"),
        ("invest", "理财", "chart.line.uptrend.xyaxis", "interest-in 利息,stock 股票基金,dividend 分红,rent-in 租金"),
        ("side", "副业", "lightbulb", "parttime 兼职,royalty 稿费版税,resale 二手转卖"),
        ("gift-in", "人情", "gift", "redpacket-in 红包,cashgift-in 礼金"),
        ("other-in", "其他", "ellipsis", "refund 退款,prize 中奖"),
    ]

    struct Group: Identifiable {
        let category: Category
        let subs: [Category]
        var id: String { category.key }
    }

    private static func build(_ table: [(String, String, String, String)], income: Bool) -> [Group] {
        table.map { key, label, symbol, subs in
            Group(
                category: Category(key: key, label: label, symbol: symbol, group: key, income: income),
                subs: subs.split(separator: ",").map { pair in
                    let parts = pair.split(separator: " ", maxSplits: 1)
                    return Category(key: String(parts[0]), label: String(parts[1]), symbol: symbol, group: key, income: income)
                })
        }
    }

    static let expense = build(expenseTable, income: false)
    static let income = build(incomeTable, income: true)

    static func groups(income: Bool) -> [Group] { income ? Categories.income : expense }

    private static let all: [String: Category] = {
        var map: [String: Category] = [:]
        for g in expense + income {
            map[g.category.key] = g.category
            for s in g.subs { map[s.key] = s }
        }
        return map
    }()

    /// Any key, group or sub; an unknown one shows as its own key under 其他.
    static func find(_ key: String) -> Category {
        all[key] ?? Category(key: key, label: key, symbol: "ellipsis", group: "other", income: false)
    }

    static func group(of key: String) -> Category {
        all[find(key).group] ?? find("other")
    }
}
