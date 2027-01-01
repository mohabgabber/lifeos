// Rebuild from the unzipped European Central Bank eurofxref-hist.csv.
import { readFileSync, writeFileSync, mkdirSync } from "node:fs";
import { createHash } from "node:crypto";
const [header, ...rows] = readFileSync(process.argv[2], "utf8")
  .trim()
  .split(/\r?\n/);
const keys = ["USD", "GBP", "CHF", "JPY", "AUD", "CAD", "SEK"];
const indexes = keys.map((code) => header.split(",").indexOf(code));
const lines = rows
  .map((row) => row.split(","))
  .filter(([date]) => date >= "1999-01-04" && date <= "2025-12-31")
  .reverse();
if (
  lines.length < 6800 ||
  lines[0][0] !== "1999-01-04" ||
  lines.at(-1)[0] !== "2025-12-31"
)
  throw Error("Incomplete ECB archive");
const series = lines.map(([date, ...fields], i) => {
  if (i && date <= lines[i - 1][0]) throw Error("Duplicate or unsorted fixing");
  const record = { date };
  indexes.forEach((index, j) => {
    const price = Number(fields[index - 1]);
    if (!(price > 0)) throw Error(date + " " + keys[j]);
    record[j === 0 ? "value" : keys[j]] = price;
  });
  return record;
});
const output = new URL("../backend/careers_data/", import.meta.url);
mkdirSync(output, { recursive: true });
const data = JSON.stringify(series) + "\n";
writeFileSync(new URL("ecb.json", output), data);
console.log(
  series.length,
  series[0],
  series.at(-1),
  createHash("sha256").update(data).digest("hex"),
);
