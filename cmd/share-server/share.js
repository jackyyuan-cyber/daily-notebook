// The one script a shared page runs (served by share-server, allowed by the
// page's CSP). It only reads what the page already has.
(function () {
  // HTML blocks run sandboxed and report their height.
  addEventListener("message", function (e) {
    var d = e.data;
    if (!d || typeof d.__dnHtml !== "string" || typeof d.h !== "number") return;
    var frames = document.querySelectorAll("iframe[data-dn-html]");
    for (var i = 0; i < frames.length; i++) {
      if (frames[i].contentWindow === e.source) {
        frames[i].style.height = Math.max(40, Math.min(d.h, 6000)) + "px";
      }
    }
  });
  // Spreadsheet tabs.
  document.addEventListener("click", function (e) {
    var b = e.target.closest && e.target.closest(".sheet-tabs button[data-i]");
    if (!b) return;
    var block = b.closest(".sheet-block");
    var i = b.getAttribute("data-i");
    block.querySelectorAll(".sheet-tabs button").forEach(function (x) {
      x.classList.toggle("on", x === b);
    });
    block.querySelectorAll(".sheet-pane").forEach(function (p) {
      p.hidden = p.getAttribute("data-i") !== i;
    });
  });
})();
