// CloudWatch reports UTC days. Keep missing days in the domain but out of the
// series so neither the cursor nor a connecting line invents measurements.
const DAY = 86400000;
const dayOf = sample => Math.floor(Date.parse(sample.Time) / DAY);
const shortDate = new Intl.DateTimeFormat("en-US", {month:"short", day:"numeric", timeZone:"UTC"});
const fullDate = new Intl.DateTimeFormat("en-US", {month:"short", day:"numeric", year:"numeric", timeZone:"UTC"});
const compact = new Intl.NumberFormat("en-US", {notation:"compact", maximumFractionDigits:1});

function amount(value, storage) {
  if (!storage) return value.toLocaleString("en-US");
  const units = ["B", "KiB", "MiB", "GiB", "TiB", "PiB", "EiB"];
  const index = Math.min(units.length-1, Math.floor(Math.log(Math.max(1,value))/Math.log(1024)));
  return (value / 1024**index).toLocaleString("en-US", {maximumFractionDigits:2}) + " " + units[index];
}

function timeline(data, days) {
  if (!data?.length) return null;
  const end = dayOf(data.at(-1));
  const start = end - days + 1;
  const samples = data.filter(sample => dayOf(sample) >= start);
  const peak = Math.max(...samples.map(s => s.Value));
  const magnitude = 10 ** Math.floor(Math.log10(Math.max(1,peak) / 4));
  const step = Math.max(1, Math.ceil(peak / (4*magnitude)) * magnitude);
  const points = samples.map((sample, i) => ({
    ...sample,
    x: (dayOf(sample)-start)/(days-1),
    y: 1 - sample.Value/(4*step),
    gap: !i || dayOf(sample)-dayOf(samples[i-1]) > 1
  }));
  return {points, step, start, end};
}

function nearest(points, fraction) {
  let found = 0;
  for (let i=1; i<points.length; i++) {
    if (Math.abs(points[i].x-fraction) < Math.abs(points[found].x-fraction)) found = i;
  }
  return found;
}
