import Foundation
import Testing
@testable import XbinAgent

/// Several waiting requests as one approval (D372): web/chat/permgroup.js's
/// cases (hack/chat-permgroup.test.mjs), the same ten requests — the
/// permset agent's (sdk/acp/acptest) — through the Swift port.
@Suite struct PermGroupTests {
    static let opts: [PermissionOption] = [PermissionOption(optionId: "once", name: "Allow once", kind: .init(rawValue: "allow_once")),
                                           PermissionOption(optionId: "always", name: "Always allow", kind: .init(rawValue: "allow_always")),
                                           PermissionOption(optionId: "no", name: "Reject", kind: .init(rawValue: "reject_once"))]

    static func perm(_ n: Int, _ title: String, _ kind: String = "execute", options: [PermissionOption] = opts,
                     rule: Bool = true, meta: PermissionMeta? = nil) -> PermissionRequest {
        PermissionRequest(pid: "p\(n)", toolCall: ToolCallRef(id: "t\(n)", title: title, kind: kind), options: options,
                          rule: rule ? PermissionRule(kind: kind, title: title, scoped: true) : nil, meta: meta)
    }

    static func ten() -> [PermissionRequest] {
        [perm(1, "npm test"), perm(2, "Edit src/app.js", "edit"), perm(3, "npm test"), perm(4, "Edit src/style.css", "edit"),
         perm(5, "go vet ./..."), perm(6, "npm test"), perm(7, "Edit README.md", "edit"),
         perm(8, "rm -rf build", meta: PermissionMeta(description: "Deletes the build folder and everything in it.", defaultToNo: true)),
         perm(9, "Fetch https://example.com/api", "fetch"), perm(10, "npm run lint")]
    }

    let arm = PermGroup.armMs

    @Test func whichRequestsGroup() {
        let ps = Self.ten()
        let plan = Self.perm(11, "Ready to code?", "switch_mode")
        let onlyAlways = Self.perm(12, "ls", options: [PermissionOption(optionId: "a", name: "", kind: .init(rawValue: "allow_always")),
                                                       PermissionOption(optionId: "no", name: "", kind: .init(rawValue: "reject_once"))])
        let raises = Self.perm(13, "ls", options: [PermissionOption(optionId: "bypass", name: "", kind: .init(rawValue: "allow_once"), explicit: true),
                                                   PermissionOption(optionId: "no", name: "", kind: .init(rawValue: "reject_once"))])
        let bare = Self.perm(14, "ls", options: [])
        let g = PermGroup.group(ps + [plan, onlyAlways, raises, bare])
        #expect(g.lines.count == 11)
        #expect(g.out.map(\.pid) == ["p11", "p12", "p13"])
        #expect(g.lines.contains { $0.pid == "p14" })
        #expect(!PermGroup.groupable(plan), "a mode switch, even without plan text")
        // one plain request is its own card, as before
        let one = PermGroup.group([ps[0], plan])
        #expect(one.lines.isEmpty && one.out.map(\.pid) == ["p1", "p11"])
        #expect(PermGroup.allowAnswer(bare) == .decision("allow_once"))
        #expect(PermGroup.denyAnswer(bare) == .decision("reject_once"))
        #expect(PermGroup.allowAnswer(ps[0]) == .option("once"))
        #expect(PermGroup.denyAnswer(ps[0]) == .option("no"))
        #expect(PermGroup.allowAnswer(raises) == nil)
        #expect(PermGroup.alwaysOf(Self.perm(15, "x", rule: false)) == nil, "no rule to scope it: no always")
    }

    @Test func allStartTickedButTheWarnedOneAndAllowArmsAfter600ms() {
        let ps = Self.ten()
        var st = PermGroup.Memory()
        var s = PermGroup.state(ps, &st, now: 1000)
        #expect(s.rows.count == 10)
        #expect(s.rows.filter { !$0.ticked }.map(\.what) == ["rm -rf build"])
        #expect(s.rows[7].caution == "Deletes the build folder and everything in it.")
        #expect(s.allowCount == 9 && PermGroup.allowLabel(s.allowCount) == "Allow 9" && s.unticked == 1)
        #expect(!s.allowArmed && s.allowPids.isEmpty, "nothing is allowed before it is armed")
        #expect(s.armsAt == 1000 + arm)
        s = PermGroup.state(ps, &st, now: 1000 + arm - 1)
        #expect(!s.allowArmed)
        s = PermGroup.state(ps, &st, now: 1000 + arm)
        #expect(s.allowArmed)
        #expect(s.allowPids == ["p1", "p2", "p3", "p4", "p5", "p6", "p7", "p9", "p10"])
        #expect(s.armsAt == nil)
        #expect(!s.rows.contains { $0.late })
    }

    @Test func untickingWaitsAgain() {
        let ps = Self.ten()
        var st = PermGroup.Memory()
        _ = PermGroup.state(ps, &st, now: 0)
        st.ticks["p8"] = true
        st.ticks["p2"] = false
        st.ticks["p4"] = false
        var s = PermGroup.state(ps, &st, now: 5000)
        #expect(s.allowCount == 8 && !s.allowArmed, "what Allow stands for changed: it waits again")
        s = PermGroup.state(ps, &st, now: 5000 + arm)
        #expect(s.allowPids == ["p1", "p3", "p5", "p6", "p7", "p8", "p9", "p10"])
        #expect(s.unticked == 2)
        for p in ps { st.ticks[p.pid] = false }
        _ = PermGroup.state(ps, &st, now: 9000)
        s = PermGroup.state(ps, &st, now: 9000 + arm)
        #expect(!s.allowArmed && PermGroup.allowLabel(s.allowCount) == "Tick one to allow")
    }

    @Test func aLateArrivalIsNeverTakenByATapOnItsWay() {
        var ps = Self.ten()
        var st = PermGroup.Memory()
        _ = PermGroup.state(ps, &st, now: 0)
        var s = PermGroup.state(ps, &st, now: 2000)
        #expect(s.allowArmed)
        ps.append(Self.perm(11, "git status"))
        s = PermGroup.state(ps, &st, now: 2100)
        let row = s.rows.last!
        #expect(row.late && row.ticked && !row.armed)
        #expect(s.allowCount == 10 && !s.allowArmed && s.allowPids.isEmpty, "the tap allows nothing: neither the ten nor the newcomer")
        #expect(s.denyPids.count == 10 && !s.denyPids.contains("p11"), "Deny takes only what was on screen")
        #expect(s.armsAt == 2100 + arm)
        s = PermGroup.state(ps, &st, now: 2100 + arm)
        #expect(s.allowArmed && s.allowPids.contains("p11"))
        #expect(s.rows.last!.late, "it stays marked new")
    }

    @Test func theTailOfTheBurstIsNotLate() {
        // ten asked at once, drawn over a few frames: the tenth a frame after the nine, or a breath before armMs, is not new
        for at in [1016.0, 1000 + arm - 1] {
            let ps = Self.ten()
            var st = PermGroup.Memory()
            _ = PermGroup.state(Array(ps.prefix(9)), &st, now: 1000)
            let s = PermGroup.state(ps, &st, now: at)
            #expect(!s.rows.contains { $0.late })
            #expect(!s.rows[9].armed)
        }
        let ps = Self.ten()
        var st = PermGroup.Memory()
        _ = PermGroup.state(Array(ps.prefix(9)), &st, now: 1000)
        #expect(PermGroup.state(ps, &st, now: 1000 + arm).rows[9].late, "once the group's first lines could be answered, it is")
    }

    @Test func attentionComingBackReArms() {
        let ps = Self.ten()
        var st = PermGroup.Memory()
        _ = PermGroup.state(ps, &st, now: 0)
        st.settledAt = 4000
        var s = PermGroup.state(ps, &st, now: 4100)
        #expect(!s.allowArmed && s.denyPids.isEmpty && s.standing.first?.armed == false)
        s = PermGroup.state(ps, &st, now: 4000 + arm)
        #expect(s.allowArmed)
    }

    @Test func oneAlwaysPerSharedRule() {
        var ps = Self.ten()
        var st = PermGroup.Memory()
        var s = PermGroup.state(ps, &st, now: 0)
        #expect(s.standing.count == 1)
        let a = s.standing[0]
        #expect(a.pids == ["p1", "p3", "p6"] && a.viaPid == "p1" && a.optionId == "always" && a.name == "Always allow")
        #expect(a.words == "‘npm test’" && !a.armed)
        s = PermGroup.state(ps, &st, now: arm)
        #expect(s.standing[0].armed)
        ps.append(Self.perm(11, "npm test"))
        s = PermGroup.state(ps, &st, now: 1000)
        #expect(s.standing[0].pids.count == 4 && !s.standing[0].armed)
        let noAlways = Self.ten().map { p -> PermissionRequest in var q = p; q.options = q.options.filter { $0.kind.rawValue != "allow_always" }; return q }
        var st2 = PermGroup.Memory()
        #expect(PermGroup.state(noAlways, &st2, now: 0).standing.isEmpty)
    }

    @Test func theWords() throws {
        let ps = Self.ten()
        #expect(PermGroup.lineWords(ps[0]) == ("run a command", "npm test"))
        #expect(PermGroup.lineWords(ps[1]) == ("edit a file", "Edit src/app.js"))
        #expect(PermGroup.ruleWords(kind: "execute", title: "") == "every request to run a command")
        #expect(PermGroup.denyLabel(10, of: 10) == "Deny all" && PermGroup.denyLabel(0, of: 3) == "Deny all" && PermGroup.denyLabel(9, of: 10) == "Deny 9")
        #expect(PermGroup.untickedWords(1) == "One unticked request stays waiting: tick it or deny it on its line.")
        #expect(PermGroup.untickedWords(2) == "2 unticked requests stay waiting: tick them or deny them on their lines.")
        #expect(PermGroup.heading(10, name: "Claude Code", where: "apps/notes") == "Claude Code asks for 10 things in apps/notes")
        let auto = try #require(PermissionResolved(json: ["pid": "p1", "optionId": "always", "by": "auto", "rule": ["kind": "execute", "title": "npm test"]]))
        #expect(PermGroup.settledWords(auto) == "your ‘Always allow’ for ‘npm test’")
        let older = try #require(PermissionResolved(json: ["pid": "p1", "by": "auto"]))
        #expect(PermGroup.settledWords(older) == nil, "an older xbind names no rule")
        let person = try #require(PermissionResolved(json: ["pid": "p1", "by": "user:a", "rule": ["kind": "x", "title": "y"]]))
        #expect(PermGroup.settledWords(person) == nil)
        for w in [PermGroup.heading(2), PermGroup.allowLabel(3), PermGroup.settledWords(auto) ?? ""] { #expect(!w.contains("·")) }
    }
}
