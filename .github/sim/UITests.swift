import XCTest
final class UITests: XCTestCase {
    let safari = XCUIApplication(bundleIdentifier: "com.apple.mobilesafari")
    let sb = XCUIApplication(bundleIdentifier: "com.apple.springboard")
    var n = 0
    func shot(_ s: String) { n += 1; try? XCUIScreen.main.screenshot().pngRepresentation.write(to: URL(fileURLWithPath: "/tmp/sim/\(String(format: "%02d", n))-\(s).png")) }
    func dump(_ a: XCUIApplication, _ s: String) { try? a.debugDescription.write(toFile: "/tmp/sim/\(s).txt", atomically: true, encoding: .utf8) }
    func web(_ a: XCUIApplication, _ text: String, _ t: TimeInterval = 10) -> XCUIElement? {
        let e = a.webViews.buttons.matching(NSPredicate(format: "label CONTAINS[c] %@", text)).firstMatch
        return e.waitForExistence(timeout: t) ? e : nil
    }
    func find(_ a: XCUIApplication, _ text: String, _ t: TimeInterval = 10) -> XCUIElement? {
        let e = a.descendants(matching: .any).matching(NSPredicate(format: "label CONTAINS[c] %@", text)).firstMatch
        return e.waitForExistence(timeout: t) ? e : nil
    }
    func leaveFull(_ a: XCUIApplication) {
        a.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.7)).tap(); usleep(700_000)
        a.coordinate(withNormalizedOffset: CGVector(dx: 0.07, dy: 0.12)).tap()
        sleep(3)
    }
    func testSite() throws {
        continueAfterFailure = true
        let link = try String(contentsOfFile: "/tmp/run/link", encoding: .utf8)
        safari.launch(); sleep(3)
        for b in ["Continue", "Not Now", "Close"] where safari.buttons[b].exists { safari.buttons[b].tap(); sleep(1) }
        XCUIDevice.shared.orientation = .landscapeLeft; sleep(2)
        safari.open(URL(string: link)!); sleep(5); shot("aberto")
        func play(_ t: TimeInterval) -> XCUIElement? { web(safari, "Continuar", t) ?? web(safari, "Jogar", 2) ?? web(safari, "Outro Jogo", 2) }
        if play(25) == nil { shot("nao-achou"); web(safari, "Tentar de novo", 1)?.tap(); web(safari, "Usar neste", 1)?.tap() }
        guard let g = play(25) else { dump(safari, "sem-jogos"); return XCTFail("no library") }
        sleep(1); g.tap()
        for t in ["1s", "3s", "6s-parado", "9s", "12s"] { usleep(t == "1s" ? 900_000 : 1_900_000); shot(t) }
        sleep(6); shot("depois-da-segunda"); sleep(5); shot("fim"); dump(safari, "full")
        XCUIDevice.shared.orientation = .portrait; sleep(4); shot("retrato")
    }
}
