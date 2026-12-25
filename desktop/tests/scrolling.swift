// Run from desktop with 'swift tests/scrolling.swift'. Use the same layout
// engine as Wails on macOS without opening a window or connecting to AWS.
import AppKit
import WebKit

let frontend = URL(fileURLWithPath: FileManager.default.currentDirectoryPath)
    .appendingPathComponent("frontend")
let fixture = """
window.go = { main: { App: {
    Settings: async () => ({ Demo: true, Workers: 5, Profile: "offline", Endpoint: "" }),
    Buckets: async () => Array.from({length: 90}, (_, i) => ({Name: "atlas-build-artifacts-" + i})),
    Inspect: async Name => ({Name, Region: "us-west-2", Estimate: 32, History: [8, 16, 32].map((Value,i)=>({Time:new Date(Date.UTC(2025,11,30+i)).toISOString(),Value})),
                             Updated: "2026-01-01T00:00:00Z"})
}}};
"""

let checks = """
(() => {
    const find = selector => document.querySelector(selector);
    const assert = (ok, message) => { if (!ok) throw Error(message); };
    const main = find("main"), list = find("nav"), dialog = find("dialog");
    const top = el => el.getBoundingClientRect().top;
    const searchTop = top(find(".search"));
    assert(find("#chart").clientHeight > 0, "Missing chart");
    const chart = find("#chart");
    assert(chart.getAttribute("aria-valuenow") === "2", "Latest reading missing");
    chart.dispatchEvent(new KeyboardEvent("keydown", {key:"ArrowLeft", bubbles:true}));
    assert(find("#reading").textContent === "16", "Cursor skipped a sample");
    find("#week").click();
    assert(find("#week").getAttribute("aria-pressed") === "true", "Range control failed");
    assert(find("#peak").textContent === "32" && find("#delta").textContent === "+24", "Range summary failed");
    const grid = find("#grid").getBoundingClientRect();
    chart.dispatchEvent(new PointerEvent("pointermove", {clientX:grid.left}));
    assert(find("#reading").textContent === "8", "Pointer did not snap to first sample");
    assert(find("#sample").getBoundingClientRect().right <= grid.right, "Readout overflows plot");
    assert(main.scrollWidth === main.clientWidth, "Content wider than pane");
    assert(main.scrollHeight === main.clientHeight, "Overview scrolls with ordinary content");
    for (const el of [document.documentElement, document.body, list, main, dialog]) {
        assert(getComputedStyle(el).overscrollBehaviorY === "none", el.tagName + " allows overscroll");
    }

    const scrollToEnd = (pane, control) => {
        pane.scrollTop = pane.scrollHeight;
        assert(pane.scrollTop > 0, pane.tagName + " cannot scroll");
        assert(control.getBoundingClientRect().bottom <= innerHeight, "Control below viewport");
    };
    scrollToEnd(list, list.lastElementChild);
    find("#endpoint").textContent = "long-endpoint-".repeat(150);
    scrollToEnd(main, find("#review"));
    find("#progress").textContent = "error details ".repeat(600);
    dialog.showModal();
    scrollToEnd(dialog, find("#cancel"));
    window.scrollTo(0, 9999);
    assert(scrollY === 0 && top(find("header")) === 0, "Window moved");
    assert(top(find(".search")) === searchTop && list.scrollTop > 0, "Sidebar moved");
})()
"""

class LayoutTest: NSObject, WKNavigationDelegate {
    var sizes = [(850, 620), (1130, 760), (1280, 720), (1500, 625)]
    var view: WKWebView?

    func runNext() {
        guard let (width, height) = sizes.popLast() else { exit(0) }
        print("Testing WebKit at \(width) × \(height)")
        let config = WKWebViewConfiguration()
        config.websiteDataStore = .nonPersistent()
        config.userContentController.addUserScript(WKUserScript(
            source: fixture, injectionTime: .atDocumentStart, forMainFrameOnly: true))
        let frame = NSRect(x: 0, y: 0, width: width, height: height)
        view = WKWebView(frame: frame, configuration: config)
        view?.navigationDelegate = self
        view?.loadFileURL(frontend.appendingPathComponent("index.html"), allowingReadAccessTo: frontend)
    }

    func webView(_ webView: WKWebView, didFinish navigation: WKNavigation!) {
        webView.evaluateJavaScript(checks) { _, error in
            if let error { print(error); exit(1) }
            self.runNext()
        }
    }
}

_ = NSApplication.shared
let test = LayoutTest()
test.runNext()
DispatchQueue.main.asyncAfter(deadline: .now() + 30) { print("WebKit timed out"); exit(1) }
RunLoop.main.run()
