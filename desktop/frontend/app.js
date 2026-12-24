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
    target = selected = null;
    notice(buckets.length ? "No matches. Try a different name." : "No buckets found.");
  }
}

async function inspect(bucket) {
  const current = ++revision;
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
    $("#estimate").textContent = info.Estimate == null ? "Unavailable" : format(info.Estimate);
    $("#updated").textContent = info.Estimate == null ? "" : "Updated " + date(info.Updated);
    plot(info.History || []);
    notice("");
  } catch (err) {
    if (current === revision) notice("Could not inspect " + bucket.Name + ". Select it to retry.\n\n" + err);
  }
}

function plot(data) {
  $("#chart").toggleAttribute("hidden", data.length < 2);
  $("#samples").textContent = data.length > 1 ? data.length + " recent samples" : "No history available";
  if (data.length < 2) return;
  const max = Math.max(...data, 1);
  const points = data.map((v, i) => [592 * i / (data.length - 1), 112 - 100 * v / max]);
  const path = "M" + points.map(point => point.join(",")).join(" L");
  $("#trend").setAttribute("d", path);
  $("#area").setAttribute("d", path + " L592 120 H0 Z");
  $("#point").setAttribute("cx", 592);
  $("#point").setAttribute("cy", points.at(-1)[1]);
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
    $("#mode").textContent = settings.Demo ? "Offline demo" : "Live AWS";
    $("#mode").classList.toggle("live", !settings.Demo);
    $("#profile").textContent = $("#profile").title = "Profile   ·   " + (settings.Profile || "default");
    $("#workers").textContent = settings.Workers + " workers";
    $("#endpoint").textContent = settings.Endpoint;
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
      if (!modal.open && event.key === "/" && event.target !== $("#filter")) {
        event.preventDefault();
        $("#filter").focus();
      }
    };
    await refresh();
  } catch (err) {
    notice("Could not open the desktop connection. " + err);
  }
});
