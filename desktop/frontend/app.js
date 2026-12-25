"use strict";

const $ = selector => document.querySelector(selector);
const format = n => n.toLocaleString();
const date = s => new Date(s).toLocaleDateString(undefined, {dateStyle: "medium"});
const modal = $("dialog");
let api, settings, selected, target;
let buckets = [];
let revision = 0;
let phase = "browse";

function notice(message) {
  $("#notice").textContent = message;
  $("#notice").hidden = !message;
  $("article").hidden = !!message;
}

async function refresh() {
  $("#refresh").disabled = $("#filter").disabled = true;
  revision++;
  resetMetrics();
  target = null;
  notice("Loading buckets…");
  $("nav").replaceChildren();
  $("#count").textContent = "…";
  try {
    buckets = (await api.Buckets() || []).filter(b => b.Name);
    renderList();
  } catch (err) {
    buckets = [];
    $("#count").textContent = "0";
    notice("Could not load buckets. Check your profile and refresh.\n\n" + err);
  } finally {
    $("#refresh").disabled = $("#filter").disabled = false;
  }
}

function renderList() {
  const query = $("#filter").value.toLowerCase().trim();
  const matches = buckets.filter(b => b.Name.toLowerCase().includes(query));
  const list = $("nav");
  list.replaceChildren();
  $("#count").textContent = matches.length;
  for (const bucket of matches) {
    const item = document.createElement("button");
    item.innerHTML = '<svg aria-hidden="true"><use href="#bucket"/></svg><span></span>';
    item.lastChild.textContent = item.title = bucket.Name;
    item.onclick = () => inspect(bucket);
    list.append(item);
  }
  if (matches.length) {
    inspect(matches.find(b => b.Name === selected?.Name) || matches[0]);
  } else {
    revision++;
    resetMetrics();
    target = selected = null;
    notice(buckets.length ? "No matches. Try a different name." : "No buckets found.");
  }
}

async function inspect(bucket) {
  const current = ++revision;
  resetMetrics();
  selected = bucket;
  target = null;
  for (const button of $("nav").children) {
    button.setAttribute("aria-current", String(button.title === bucket.Name));
  }
  notice("Inspecting " + bucket.Name + "…");
  try {
    const info = await api.Inspect(bucket.Name);
    if (current !== revision) return;
    if (info.Name !== bucket.Name || !info.Region) throw Error("Missing bucket metadata");
    target = info;
    $("h1").textContent = info.Name;
    $("#region").textContent = info.Region;
    $("#created").textContent = bucket.CreationDate ? "Created " + date(bucket.CreationDate) : "Creation date unavailable";
    notice("");
    await showMetric();
  } catch (err) {
    if (current === revision) notice("Could not inspect " + bucket.Name + ". Select it to retry.\n\n" + err);
  }
}

let storage = false, days = 30, sizes, pending, series, reading = 0;
function resetMetrics() {
  sizes = pending = series = null;
}

async function showMetric() {
  const id = revision;
  $("#objects").setAttribute("aria-pressed", String(!storage));
  $("#size").setAttribute("aria-pressed", String(storage));
  $("#week").setAttribute("aria-pressed", String(days===7));
  $("#month").setAttribute("aria-pressed", String(days===30));
  if (!target) return;
  if (storage && !sizes) {
    emptyPlot("Loading storage size…");
    try {
      pending ??= api.Storage(target.Name);
      const result = await pending;
      if (id!==revision) return;
      sizes=result || [];
    } catch {
      if (id!==revision) return;
      pending=null;
      if (storage) emptyPlot("Storage size unavailable. Refresh buckets to retry.");
      return;
    }
    if (!storage) return;
  }
  series=timeline(storage ? sizes : target.History, days);
  if (!series) {
    emptyPlot("No CloudWatch samples for this metric.");
    return;
  }
  $("#chart").hidden=false;
  $("#chart-note").hidden=true;
  $("#readings").hidden=false;
  const {points,step,start,end}=series;
  const grid=$("#grid");
  grid.replaceChildren();
  for(let i=0;i<=4;i++){
    const value=(4-i)*step;
    const y=document.createElement("span");
    y.className="y-tick";
    y.style.top=25*i+"%";
    y.textContent=storage ? amount(value,true) : compact.format(value);
    grid.append(y);
    const x=document.createElement("span");
    x.className="x-tick";
    const day=start+Math.round((end-start)*i/4);
    x.style.left=100*(day-start)/(end-start)+"%";
    x.textContent=shortDate.format(day*DAY);
    grid.append(x);
  }
  // Half-day steps keep observations centered. Close runs at missing days.
  const line=[], fill=[];
  let runStart;
  points.forEach((p,i) => {
    const x=p.x*1000, y=p.y*400;
    if(p.gap) runStart=x;
    const mid=p.gap ? x : (x+points[i-1].x*1000)/2;
    const part=p.gap ? "M"+x+" "+y : "H"+mid+"V"+y+"H"+x;
    line.push(part);
    fill.push(part);
    if(!points[i+1] || points[i+1].gap) fill.push("V400 H"+runStart+"Z");
  });
  $("#line").setAttribute("d",line.join(" "));
  $("#area").setAttribute("d",fill.join(" "));
  for(let i=0;i<points.length;i++){
    const dot=document.createElement("span");
    dot.className="sample";
    dot.style.left=100*points[i].x+"%";
    dot.style.top=100*points[i].y+"%";
    dot.style.height=100*(1-points[i].y)+"%";
    grid.append(dot);
  }
  $("#chart").setAttribute("aria-valuemax",points.length-1);
  $("#chart").setAttribute("aria-label",storage ? "Storage size history" : "Object count history");
  const latest=points.at(-1);
  $("#estimate").textContent=amount(latest.Value,storage);
  const first=points[0];
  const values=points.map(p=>p.Value);
  const rangeStart=shortDate.format(Date.parse(first.Time));
  const rangeEnd=fullDate.format(Date.parse(latest.Time));
  $("#updated").textContent=(storage?"Storage":"Objects")+" · "+(points.length>1 ? rangeStart+" – " : "")+rangeEnd+" UTC";
  $("#peak").textContent=amount(Math.max(...values),storage);
  $("#low").textContent=amount(Math.min(...values),storage);
  $("#estimate").title=rangeEnd+" UTC · "+format(latest.Value)+(storage?" bytes":" objects");
  const change=latest.Value-first.Value;
  const sign=change>0?"+":change<0?"−":"";
  $("#delta").textContent=points.length===1 ? "—" : sign+amount(Math.abs(change),storage);
  readAt(points.length-1);
}

function emptyPlot(message) {
  series=null;
  $("#readings").hidden=$("#chart").hidden=true;
  $("#chart-note").hidden=false;
  $("#chart-note").textContent=message;
}

function readAt(index) {
  if (!series) return;
  const {points}=series;
  reading=Math.max(0,Math.min(index,points.length-1));
  const sample=points[reading];
  const date=fullDate.format(Date.parse(sample.Time));
  const value=amount(sample.Value,storage);
  $("#guide").style.left=100*sample.x+"%";
  $("#pin").style.top=100*sample.y+"%";
  $("#chart").setAttribute("aria-valuenow",reading);
  const exact=format(sample.Value)+(storage?" bytes":" objects");
  $("#chart").setAttribute("aria-valuetext",date+" UTC, "+exact);
  $("#sample").style.right=sample.x>.5 ? "12px" : "auto";
  $("#sample").style.left=sample.x>.5 ? "auto" : "12px";
  $("#sample").style.top=sample.y<.5 ? "auto" : "4px";
  $("#sample").style.bottom=sample.y<.5 ? "4px" : "auto";
  $("#observed").textContent=date+" UTC";
  $("#reading").textContent=value;
  $("#reading").title=exact;
}

function connectChart() {
  $("#objects").onclick = () => { storage=false; return showMetric(); };
  $("#size").onclick = () => { storage=true; return showMetric(); };
  $("#week").onclick = () => { days=7; return showMetric(); };
  $("#month").onclick = () => { days=30; return showMetric(); };
  const chart = $("#chart");
  chart.onpointermove = event => {
    if (!series) return;
    const {left,width} = $("#grid").getBoundingClientRect();
    readAt(nearest(series.points, (event.clientX-left)/width));
  };
  chart.onpointerdown = event => { chart.focus(); chart.onpointermove(event); };
  chart.onkeydown = event => {
    if (!series) return;
    const keys = {ArrowLeft:reading-1,ArrowRight:reading+1,Home:0,End:series.points.length-1};
    if (Object.hasOwn(keys,event.key)) {
      event.preventDefault();
      readAt(keys[event.key]);
    }
  };
}

function review() {
  if (!target || phase !== "browse") return;
  phase = "review";
  $("#target").textContent = target.Name;
  $("#step").textContent = settings.Demo ? "OFFLINE SIMULATION" : target.Region;
  $("#title").textContent = "Review deletion";
  $("#explanation").textContent = "All objects, versions and delete markers will be removed. This cannot be undone.";
  $("#progress").textContent = $("#typed").value = "";
  $("#ack").hidden = true;
  $("#permanent").checked = false;
  $("#entry").hidden = $("#next").hidden = false;
  $("#next").disabled = true;
  $("#next").textContent = "Continue";
  $("#cancel").textContent = "Cancel";
  modal.showModal();
  $("#typed").focus();
}

async function advance() {
  if ($("#typed").value !== target.Name) return;
  if (phase === "review") {
    phase = "confirm";
    $("#entry").hidden = true;
    $("#title").textContent = "Empty this bucket now?";
    $("#explanation").textContent = settings.Demo ? "This rehearsal uses sample data only." :
      "Permanently delete every version in " + target.Region + ". Completed deletions cannot be restored.";
    $("#next").textContent = settings.Demo ? "Simulate deletion" : "Empty bucket";
    $("#next").disabled = true;
    $("#ack").hidden = false;
    $("#cancel").focus();
    return;
  }
  if (phase !== "confirm" || !$("#permanent").checked) return;
  $("#ack").hidden = true;
  phase = "starting";
  $("#next").hidden = $("#cancel").disabled = true;
  try {
    await api.Start($("#typed").value, $("#permanent").checked);
    phase = "running";
    $("#cancel").disabled = false;
    $("#cancel").textContent = "Stop";
    $("#title").textContent = settings.Demo ? "Simulating deletion…" : "Deleting versions…";
    $("#explanation").textContent = "Keep this window open. Stopping cannot restore completed deletions.";
    poll(Date.now());
  } catch (err) {
    finish("Could not start", String(err));
  }
}

async function poll(start) {
  try {
    const state = await api.Status();
    const seconds = Math.floor((Date.now() - start) / 1000);
    $("#progress").textContent = format(state.Removed) + " removed   ·   " + format(state.Failed) + " failed   ·   " + seconds + "s";
    if (state.Done) {
      if (state.Error || state.Failed) finish("Cleanup incomplete", state.Error || "Some versions could not be removed.");
      else if (state.Stopped) finish("Stopped", "Completed deletions remain in effect.");
      else finish(settings.Demo ? "Simulation complete" : "Cleanup complete", settings.Demo ?
        "The demo inventory resets automatically." : "The bucket remains. CloudWatch estimates may take time to update.");
      return;
    }
  } catch (err) {
    $("#progress").textContent = "Reconnecting… " + err;
  }
  setTimeout(() => poll(start), 180);
}

function finish(title, explanation) {
  phase = "done";
  $("#title").textContent = title;
  $("#explanation").textContent = explanation;
  $("#cancel").disabled = false;
  $("#cancel").textContent = "Done";
  $("#cancel").focus();
}

async function cancel() {
  if (phase === "starting") return;
  if (phase === "running") {
    $("#cancel").disabled = true;
    try {
      await api.Stop();
      if (phase === "running") $("#title").textContent = "Stopping…";
    } catch (err) {
      $("#cancel").disabled = false;
      $("#explanation").textContent = "Could not stop. " + err;
    }
    return;
  }
  modal.close();
  if (phase === "done") inspect(selected);
  phase = "browse";
}

window.addEventListener("load", async () => {
  try {
    api = window.go.main.App;
    settings = await api.Settings();
    $("#mode").textContent = settings.Demo ? "[Offline demo]" : "[Live AWS]";
    $("#mode").classList.toggle("live", !settings.Demo);
    $("#profile").textContent = $("#profile").title = "Profile  " + (settings.Profile || "default");
    $("#workers").textContent = settings.Workers + " workers";
    $("#endpoint").textContent = settings.Endpoint;
    connectChart();
    $("#filter").oninput = renderList;
    $("#refresh").onclick = refresh;
    $("#review").onclick = review;
    $("#typed").oninput = () => { $("#next").disabled = $("#typed").value !== target.Name; };
    $("#permanent").onchange = () => { $("#next").disabled = !$("#permanent").checked; };
    $("#next").onclick = advance;
    $("#cancel").onclick = cancel;
    modal.oncancel = event => {
      event.preventDefault();
      if (phase !== "running") cancel();
    };
    document.onkeydown = event => {
      if (modal.open || event.target === $("#filter") || event.ctrlKey || event.metaKey || event.altKey) return;
      if (event.key === "m" && target) {storage=!storage; showMetric();}
      if (event.key === "t" && target) {days=days===30?7:30; showMetric();}
      if (series && event.target !== $("#chart") && ["ArrowLeft","ArrowRight"].includes(event.key)) {
        $("#chart").focus();
        $("#chart").onkeydown(event);
      }
      if (event.key === "/") {
        event.preventDefault();
        $("#filter").focus();
      }
    };
    await refresh();
  } catch (err) {
    notice("Could not open the desktop connection. " + err);
  }
});
