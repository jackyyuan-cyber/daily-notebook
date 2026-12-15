// The stylesheet inlined into every shared page: the app's reading look
// (system type, graphite neutrals, amber accent), light or dark by the
// reader's system, and narrow screens first. Ported from src/share/style.ts;
// figure.chart (Mermaid diagrams) came after.

package sharerender

// CSS is the page stylesheet (SHARE_CSS in style.ts).
const CSS = `
:root{color-scheme:light dark;--bg:#fff;--surface:#f2f3f5;--border:#e5e7ea;--border-strong:#d1d4d9;--text:#17181a;--text-2:#4a4e55;--text-3:#868b93;--accent:#b7791f;--mark:#fde9a8;
--kw:#b5487c;--str:#3a8a4f;--num:#b86b1f;--fn:#2f6fb3;--type:#7a52b3}
@media (prefers-color-scheme:dark){:root{--bg:#121315;--surface:#1c1d20;--border:#2a2c30;--border-strong:#3a3d42;--text:#e6e7e9;--text-2:#b4b7bd;--text-3:#7d828a;--accent:#e0a040;--mark:#5a4718;
--kw:#e37aa8;--str:#7cc58e;--num:#e3a55f;--fn:#79aef0;--type:#b597e8}}
*{box-sizing:border-box}
html{-webkit-text-size-adjust:100%}
body{margin:0;background:var(--bg);color:var(--text);font:16px/1.75 -apple-system,BlinkMacSystemFont,"SF Pro Text","PingFang SC","Hiragino Sans GB","Microsoft YaHei","Helvetica Neue",sans-serif;-webkit-font-smoothing:antialiased}
main{max-width:760px;margin:0 auto;padding:56px 24px 64px}
header{margin-bottom:28px}
h1{font-size:30px;line-height:1.3;margin:0;font-weight:700;letter-spacing:-.01em}
.sub{margin-top:6px;color:var(--text-3);font-size:14px}
footer{margin-top:56px;padding-top:16px;border-top:1px solid var(--border);color:var(--text-3);font-size:13px}
a{color:var(--accent);text-decoration:none}
a:hover{text-decoration:underline}
.prose{overflow-wrap:anywhere}
.prose>*:first-child{margin-top:0}
.prose p{margin:.5em 0}
.prose h2{font-size:23px;line-height:1.35;margin:1.6em 0 .5em}
.prose h3{font-size:19px;line-height:1.4;margin:1.4em 0 .4em}
.prose h4{font-size:17px;margin:1.2em 0 .4em}
.prose ul,.prose ol{padding-left:1.5em;margin:.5em 0}
.prose li>p{margin:.15em 0}
.prose blockquote{margin:.8em 0;padding:.1em 0 .1em 1em;border-left:3px solid var(--border-strong);color:var(--text-2)}
.prose hr{border:0;border-top:1px solid var(--border);margin:2em 0}
.prose mark{background:var(--mark);color:inherit;border-radius:2px;padding:0 2px}
.prose code{font:.88em/1.5 "SF Mono",ui-monospace,Menlo,Consolas,monospace;background:var(--surface);border-radius:4px;padding:.1em .35em}
.prose pre{background:var(--surface);border-radius:8px;padding:14px 16px;overflow-x:auto;margin:.9em 0}
.prose pre code{background:none;padding:0;font-size:13.5px;line-height:1.6}
.hljs-comment,.hljs-quote{color:var(--text-3);font-style:italic}
.hljs-keyword,.hljs-selector-tag,.hljs-built_in,.hljs-literal{color:var(--kw)}
.hljs-string,.hljs-regexp,.hljs-addition{color:var(--str)}
.hljs-number,.hljs-symbol,.hljs-variable,.hljs-template-variable{color:var(--num)}
.hljs-title,.hljs-section{color:var(--fn)}
.hljs-type,.hljs-attr,.hljs-attribute,.hljs-meta,.hljs-selector-class{color:var(--type)}
.hljs-deletion{color:#c4443c}
.prose ul.tasks{list-style:none;padding-left:.2em}
.prose li.task{display:flex;gap:.6em;align-items:flex-start}
.prose li.task>div{flex:1;min-width:0}
.prose li.task>div>p{margin:.15em 0}
.prose li.task .box{flex:none;width:16px;height:16px;margin-top:8px;border:1.5px solid var(--border-strong);border-radius:4px;font-size:11px;line-height:13px;text-align:center;color:#fff}
.prose li.task.done .box{background:var(--accent);border-color:var(--accent)}
.prose li.task.done>div{color:var(--text-3);text-decoration:line-through}
.table{overflow-x:auto;margin:.9em 0}
.prose table{border-collapse:collapse;min-width:100%;font-size:14.5px}
.prose th,.prose td{border:1px solid var(--border-strong);padding:6px 10px;text-align:left;vertical-align:top}
.prose th{background:var(--surface);font-weight:600}
.prose td p,.prose th p{margin:0}
figure.image{margin:1em 0}
figure.image img{display:block;max-width:100%;height:auto;border-radius:6px}
figure.chart{margin:1em 0}
figure.chart img{display:block;max-width:100%;height:auto;margin:0 auto}
.video{margin:1em 0;max-width:100%}
.video video{display:block;width:100%;max-height:80vh;border-radius:8px;background:#000}
.video.embed{position:relative;aspect-ratio:16/9}
.video.embed iframe{position:absolute;inset:0;width:100%;height:100%;border:0;border-radius:8px}
.html-block{margin:1em 0}
.html-block iframe{display:block;width:100%;height:200px;border:1px solid var(--border);border-radius:8px}
.sheet-block,.pdf-block,.attachment{border:1px solid var(--border);border-radius:8px;margin:1em 0;overflow:hidden}
.file-head{display:flex;align-items:center;gap:8px;padding:8px 12px;font-size:14px;background:var(--surface)}
.file-icon{color:var(--text-3)}
.file-name{font-weight:600;min-width:0;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.file-meta{color:var(--text-3);font-size:12.5px;white-space:nowrap}
.file-head .dl{margin-left:auto;font-size:13px;white-space:nowrap}
.sheet-tabs{display:flex;gap:2px;padding:4px 8px 0;border-bottom:1px solid var(--border);overflow-x:auto}
.sheet-tabs button{font:inherit;font-size:13px;border:0;background:none;color:var(--text-2);padding:4px 10px;border-radius:5px 5px 0 0;cursor:pointer;white-space:nowrap}
.sheet-tabs button.on{background:var(--surface);color:var(--text);font-weight:600}
.sheet-scroll{overflow:auto;max-height:520px}
table.grid{border-collapse:collapse;font-size:13px;min-width:0}
table.grid th,table.grid td{border:1px solid var(--border);padding:3px 8px;white-space:nowrap;max-width:320px;overflow:hidden;text-overflow:ellipsis}
table.grid thead th,table.grid tbody th{background:var(--surface);color:var(--text-3);font-weight:500;text-align:center;position:sticky}
table.grid thead th{top:0}
table.grid tbody th{left:0}
table.grid td.num{text-align:right;font-variant-numeric:tabular-nums}
.sheet-foot{padding:6px 12px;font-size:12.5px;color:var(--text-3);border-top:1px solid var(--border)}
.pdf-frame{display:block;width:100%;height:75vh;border:0;background:var(--surface)}
.link-card{display:flex;gap:12px;align-items:stretch;border:1px solid var(--border);border-radius:8px;margin:1em 0;overflow:hidden;color:inherit}
.link-card:hover{text-decoration:none;border-color:var(--border-strong)}
.link-text{flex:1;min-width:0;padding:10px 14px;display:flex;flex-direction:column;gap:2px}
.link-title{font-weight:600;font-size:15px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.link-desc{color:var(--text-2);font-size:13.5px;line-height:1.5;display:-webkit-box;-webkit-line-clamp:2;-webkit-box-orient:vertical;overflow:hidden}
.link-url{color:var(--text-3);font-size:12.5px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.link-card img{width:140px;object-fit:cover;flex:none}
.link-embed{border:1px solid var(--border);border-radius:8px;margin:1em 0;overflow:hidden}
.link-embed-head{display:flex;gap:8px;padding:6px 12px;font-size:13.5px;background:var(--surface);color:var(--text)}
.link-embed-head span{margin-left:auto;color:var(--text-3)}
.link-embed iframe{display:block;width:100%;border:0}
@media (max-width:600px){main{padding:32px 18px 48px}h1{font-size:25px}.link-card img{width:96px}.pdf-frame{height:60vh}}
@media print{footer{display:none}main{padding:0}}
`
