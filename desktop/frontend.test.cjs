// Unit-test the embedded script with a fake Wails bridge and in-memory fields.
// No browser, Node packages, network or AWS credentials are required.
const {test} = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const vm = require("node:vm");
const {setImmediate: settle} = require("node:timers/promises");

const html = fs.readFileSync("frontend/index.html", "utf8");
const script = fs.readFileSync("frontend/app.js", "utf8");

function setup(api) {
  const fields = new Map();
  function field(selector) {
    if (selector.startsWith("#")) assert.ok(html.includes('id="' + selector.slice(1) + '"'), selector);
    if (!fields.has(selector)) fields.set(selector, {
      children: [], value: "", classList: {toggle() {}},
      focus() {}, toggleAttribute() {}, setAttribute() {},
      replaceChildren() { this.children = []; },
      append(el) { this.children.push(el); },
      showModal() { this.open = true; }, close() { this.open = false; },
    });
    return fields.get(selector);
  }
  let load;
  const window = {go: {main: {App: api}}, addEventListener(_, handler) { load = handler; }};
  const document = {querySelector: field, createElement: () => ({lastChild: {}, setAttribute() {}})};
  vm.runInNewContext(script, {window, document});
  return {field, load};
}

const mock = {
  Settings: async () => ({Demo:true, Profile:"offline", Workers:5}),
  Buckets: async () => [{Name:"one"}, {Name:"two"}],
  Inspect: async Name => ({Name, Region:"test", Estimate:0, History:[0,0]}),
};

test("require both confirmations, reject repeated continue and show partial results", async () => {
  const starts = [];
  const {field, load} = setup({
    ...mock,
    Start: async (...args) => starts.push(args),
    Status: async () => ({Removed:12, Failed:1, Done:true}),
  });
  await load();
  await settle();
  assert.equal(field("h1").textContent, "one");
  assert.equal(field("#estimate").textContent, "0");
  field("#review").onclick();
  const typed = field("#typed");
  const next = field("#next");
  typed.value = "two";
  typed.oninput();
  assert.ok(next.disabled);
  await next.onclick();
  typed.value = "one";
  typed.oninput();
  assert.ok(!next.disabled);
  await next.onclick();
  await next.onclick();
  assert.deepEqual(starts, []);
  const ack = field("#permanent");
  assert.ok(next.disabled);
  ack.checked = true;
  ack.onchange();
  await next.onclick();
  assert.deepEqual(starts, [["one", true]]);
  await settle();
  assert.equal(field("#title").textContent, "Cleanup incomplete");
  assert.match(field("#progress").textContent, /12 removed.*1 failed/);
});

test("a delayed inspection cannot change the reviewed bucket", async () => {
  let release;
  const first = new Promise(resolve => {release = resolve;});
  const {field, load} = setup({...mock, Inspect: name => name === "one" ? first : mock.Inspect(name)});
  await load();
  await settle();
  await field("nav").children[1].onclick();
  release(await mock.Inspect("one"));
  await settle();
  field("#review").onclick();
  assert.equal(field("#target").textContent, "two");
});

test("UTC chart windows preserve gaps, zeroes and exact cursor positions", () => {
  const {timeline, nearest, amount} = vm.runInNewContext(
    fs.readFileSync("frontend/history.js","utf8") + "\n;({timeline, nearest, amount})");
  const samples = [1,18,19,24].map((d,i) => ({Time:Date.UTC(2026,11,d),Value:i*1000}))
    .map(s=>({...s,Time:new Date(s.Time).toISOString()}));
  const week = timeline(samples,7);
  assert.equal(week.points.length,3);
  assert.equal(week.points[0].x,0);
  assert.equal(week.points[1].gap,false);
  assert.equal(week.points[2].gap,true);
  assert.equal(nearest(week.points,.35),1);
  assert.equal(nearest(week.points,1),2);
  assert.equal(timeline(samples.slice(0,1),30).points[0].y,1);
  assert.equal(timeline([],7),null);
  assert.equal(amount(1024**3,true),"1 GiB");
  assert.equal(amount(0,true),"0 B");
});
