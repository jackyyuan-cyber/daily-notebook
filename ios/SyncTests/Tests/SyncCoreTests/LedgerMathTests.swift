// The Mac app's split and subscription tests (src/lib/*.test.ts), with the
// same numbers: a bill or a charge must come out the same on both.
import Foundation
import Testing

@testable import SyncCore

@Suite struct SplitTests {
    private let me = Member.me

    @Test func allocateSumsExactlyAndSpreadsTheRemainder() {
        #expect(MoneyMath.allocate(100, [1, 1, 1]) == [34, 33, 33])
        #expect(MoneyMath.allocate(300000, [1, 1, 1]) == [100000, 100000, 100000])
        #expect(MoneyMath.allocate(1000, [1, 3]) == [250, 750])
        #expect(MoneyMath.allocate(7, [0, 0]) == [7, 0])
    }

    @Test func equalSplitAmongThePickedMembers() {
        #expect(MoneyMath.shares(300000, .equal([me, "a", "b"])).map(\.amount) == [100000, 100000, 100000])
    }

    @Test func customSplitMustAddUp() {
        #expect(MoneyMath.splitError(1000, .amounts([(me, 400), ("a", 600)])) == nil)
        #expect(MoneyMath.splitError(1000, .amounts([(me, 400)])) == "分摊合计少于总额")
        #expect(MoneyMath.splitError(1000, .equal([])) == "至少选一个人分摊")
    }

    /// 10,000 円 at 0.0479 = ¥479.00, three ways.
    @Test func foreignSharesConvertAndStillSumToTheCNYTotal() {
        let parts = MoneyMath.cnyShares(1_000_000, "JPY", 0.0479, .equal([me, "a", "b"])).map(\.amount)
        #expect(parts.reduce(0, +) == MoneyMath.toCny(1_000_000, "JPY", 0.0479))
        #expect(parts == [15967, 15967, 15966])
        #expect(MoneyMath.mine(1_000_000, "JPY", 0.0479, .equal(["a", "b"])) == 0)
    }

    @Test func friendPaidTheHotelIPaidDinner() {
        let everyone = Split.equal([me, "a", "b"])
        let list = MoneyMath.balances(
            [me, "a", "b"],
            [.init(amount: 300000, cur: nil, payer: "a", split: everyone), .init(amount: 60000, cur: nil, payer: me, split: everyone)],
            [], rate: 1)
        #expect(list.map(\.net) == [-60000, 180000, -120000])
        #expect(MoneyMath.settleUp(list) == [.init(from: "b", to: "a", amount: 120000), .init(from: me, to: "a", amount: 60000)])
    }

    @Test func recordedSettlementsClearTheBalance() {
        let list = MoneyMath.balances(
            [me, "a"], [.init(amount: 1000, cur: nil, payer: "a", split: .equal([me, "a"]))], [.init(from: me, to: "a", amount: 500)], rate: 1)
        #expect(list.allSatisfy { $0.net == 0 })
        #expect(MoneyMath.settleUp(list).isEmpty)
    }

    @Test func formatsAnAmountInItsCurrency() {
        #expect(MoneyMath.format(150000, "JPY") == "1,500 円")
        #expect(MoneyMath.format(1250, "USD") == "$12.50")
        #expect(MoneyMath.format(7250, "") == "¥72.50")
        #expect(MoneyMath.format(123_456_789, nil) == "¥1,234,567.89")
    }

    @Test func roundsHalvesUpAsJavaScriptDoes() {
        #expect(MoneyMath.round(2.5) == 3)
        #expect(MoneyMath.round(-2.5) == -2)
        #expect(MoneyMath.round(0.49999) == 0)
    }

    @Test func readsWhatWasTyped() {
        #expect(MoneyMath.parse("12.5") == 1250)
        #expect(MoneyMath.parse("1,200") == 120000)
        #expect(MoneyMath.parse("19.99") == 1999)
        #expect(MoneyMath.parse("1.234", decimal: ".") == nil)
        #expect(MoneyMath.parse("abc") == nil)
        #expect(MoneyMath.parse("") == nil)
        #expect(MoneyMath.parse("¥ 1,234.56") == 123456)
        #expect(MoneyMath.parse("12.") == 1200)
        #expect(MoneyMath.parse(".5") == 50)
        #expect(MoneyMath.text(1250) == "12.5")
        #expect(MoneyMath.text(120000) == "1200")
        #expect(MoneyMath.text(1999) == "19.99")
    }

    /// A region whose keypad types "," for the decimal point.
    @Test func readsACommaAsTheDecimalPoint() {
        #expect(MoneyMath.parse("12,5", decimal: ",") == 1250)
        #expect(MoneyMath.parse("12,50", decimal: ",") == 1250)
        #expect(MoneyMath.parse("1.234,56", decimal: ",") == 123456)
        #expect(MoneyMath.parse("1,234", decimal: ",") == nil)
        // A comma with one or two digits after it is a decimal point anywhere.
        #expect(MoneyMath.parse("12,5", decimal: ".") == 1250)
    }

    /// A pasted string of digits must not crash the form.
    @Test func refusesAmountsTooLargeToHold() {
        #expect(MoneyMath.parse("999999999999") == 99_999_999_999_900)
        #expect(MoneyMath.parse("9999999999999") == nil)
        #expect(MoneyMath.parse("99999999999999999999") == nil)
        #expect(MoneyMath.round(1e30) > 0)
        #expect(MoneyMath.round(.nan) == 0)
        #expect(MoneyMath.toCny(MoneyMath.limit, "JPY", 999_999) > 0)
    }

    /// What the Mac app's JSON.stringify writes, and reads back in order.
    @Test func storedFormsMatchTheMacApp() {
        #expect(MoneyMath.encode(Split.equal([me, "a"])) == #"{"mode":"equal","ids":["me","a"]}"#)
        let custom = Split.amounts([("b", 600), (me, 400)])
        #expect(MoneyMath.encode(custom) == #"{"mode":"amount","amounts":{"b":600,"me":400}}"#)
        #expect(MoneyMath.parseSplit(MoneyMath.encode(custom)) == custom)
        #expect(MoneyMath.parseSplit(#"{"mode":"amount","amounts":{"z":1,"a":2,"m":3}}"#) == .amounts([("z", 1), ("a", 2), ("m", 3)]))
        #expect(MoneyMath.parseSplit(nil) == .equal([me]))
        #expect(MoneyMath.parseSplit("nonsense", fallback: [me, "a"]) == .equal([me, "a"]))

        let members = [Member(id: "m1", name: "小林"), Member(id: "m2", name: "A \"Q\"")]
        #expect(MoneyMath.encode(members) == #"[{"id":"m1","name":"小林"},{"id":"m2","name":"A \"Q\""}]"#)
        #expect(MoneyMath.parseMembers(MoneyMath.encode(members)) == members)
        #expect(MoneyMath.parseMembers(#"[{"id":"me","name":"我"},{"id":"x","name":"X"}]"#) == [Member(id: "x", name: "X")])
    }
}

@Suite struct SubscriptionTests {
    private let monthly = Cycle(unit: .month, every: 1)

    @Test func monthEndsClampThenComeBack() {
        #expect((0...3).map { monthly.charge(from: "2026-01-31", $0) } == ["2026-01-31", "2026-02-28", "2026-03-31", "2026-04-30"])
    }

    @Test func quartersCrossTheYear() {
        #expect(Cycle(unit: .month, every: 3).charge(from: "2026-11-15", 1) == "2027-02-15")
    }

    @Test func leapDayYearly() {
        let yearly = Cycle(unit: .year, every: 1)
        #expect(yearly.charge(from: "2028-02-29", 1) == "2029-02-28")
        #expect(yearly.charge(from: "2028-02-29", 4) == "2032-02-29")
    }

    @Test func weeks() {
        #expect(Cycle(unit: .week, every: 2).charge(from: "2026-12-28", 1) == "2027-01-11")
    }

    @Test func chargesBetweenAndNext() {
        #expect(monthly.charges(from: "2026-09-10", between: "2026-10-01", and: "2026-12-10") == ["2026-10-10", "2026-11-10", "2026-12-10"])
        #expect(monthly.next(from: "2026-09-10", onOrAfter: "2026-12-02") == "2026-12-10")
        #expect(monthly.next(from: "2026-09-10", onOrAfter: "2026-12-10") == "2026-12-10")
        #expect(monthly.next(from: "2027-01-01", onOrAfter: "2026-12-02") == "2027-01-01")
        #expect(monthly.upcoming(from: "2026-09-10", today: "2026-12-10", last: "2026-12-10") == "2027-01-10")
        #expect(monthly.upcoming(from: "2026-09-10", today: "2026-12-10", last: "2026-11-10") == "2026-12-10")
    }

    private func due(trackFrom: String = "2026-09-01", end: String? = nil, last: String?, today: String) -> [String] {
        Charges.due(monthly, start: "2026-09-10", trackFrom: trackFrom, end: end, last: last, today: today)
    }

    @Test func dueCharges() {
        #expect(due(last: nil, today: "2026-12-02") == ["2026-09-10", "2026-10-10", "2026-11-10"])
        #expect(due(last: "2026-10-10", today: "2026-12-02") == ["2026-11-10"])
        #expect(due(last: "2026-11-10", today: "2026-12-02") == [])
        #expect(due(trackFrom: "2026-11-01", last: nil, today: "2026-12-02") == ["2026-11-10"])
        #expect(due(end: "2026-11-10", last: nil, today: "2026-12-02") == ["2026-09-10", "2026-10-10"])
        #expect(due(last: "2026-11-10", today: "2026-12-10") == ["2026-12-10"])
    }

    @Test func costs() {
        #expect(Cycle(unit: .year, every: 1).monthly(1200) == 100)
        #expect(Cycle(unit: .month, every: 3).monthly(3000) == 1000)
        #expect(Cycle(unit: .week, every: 1).yearly(1000) == 52000)
        #expect(monthly.yearly(2500) == 30000)
    }

    @Test func since() {
        #expect(Charges.since("2024-10-05", today: "2026-12-02") == "2 年 1 个月")
        #expect(Charges.since("2026-11-20", today: "2026-12-02") == "12 天")
        #expect(Charges.since("2025-12-02", today: "2026-12-02") == "1 年")
        #expect(Charges.distance(from: "2026-12-02", to: "2026-12-05") == "3 天后")
        #expect(Charges.distance(from: "2026-12-02", to: "2026-12-03") == "明天")
        #expect(Charges.distance(from: "2026-12-02", to: "2026-11-20") == "12 天前")
    }

    @Test func labels() {
        #expect(Cycle(unit: .month, every: 3).label == "每季度")
        #expect(Cycle(unit: .month, every: 2).label == "每 2 个月")
        #expect(Cycle(unit: .month, every: 6).short == "半年")
        #expect(Charges.id("mabc123", "2026-12-02") == "mabc123-20261202")
    }
}
