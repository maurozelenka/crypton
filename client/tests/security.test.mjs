import test from "node:test";
import assert from "node:assert/strict";
import "fake-indexeddb/auto";
import { importSarif, reportText } from "../src/project/findings.ts";
import { accessAudit } from "../src/project/auditStore.ts";

const result = {
  ruleId: "EXAMPLE",
  message: { text: "Review configuration" },
  locations: [{ physicalLocation: { artifactLocation: { index: 0 }, region: { startLine: 4 } } }],
};
function report(results) {
  return JSON.stringify({
    version: "2.1.0",
    runs: [{
      tool: { driver: {
        name: "Example",
        rules: [{ id: "EXAMPLE", properties: { "security-severity": "9.1" } }],
      } },
      artifacts: [{ location: { uri: "settings.json" } }],
      results,
    }],
  });
}

test("import maps locations and severity, skips absent results and retains prior decisions", () => {
  const raw = report([result, result, { ...result, baselineState: "absent" }]);
  const { added, duplicates, skipped } = importSarif(raw, []);
  assert.equal(added.length, 1);
  assert.equal(duplicates, 1);
  assert.equal(skipped, 1);
  assert.equal(added[0].severity, "Critical");
  assert.equal(added[0].location, "settings.json:4");
  added[0].status = "Resolved";
  added[0].notes = "Reviewed on branch A";
  assert.deepEqual(importSarif(raw, added).added, []);
  assert.match(reportText("Review", { findings: added, scope: "src" }), /Resolved: 1[\s\S]*Reviewed on branch A/);
});

test("rejects incomplete or unrelated reports", () => {
  assert.throws(() => importSarif("{}", []));
  assert.throws(() => importSarif('{"version":"2.1.0","runs":[{}]}', []));
});

test("project storage serializes competing edits and isolates roots", async () => {
  const first = await accessAudit("one");
  const writes = await Promise.allSettled(["a", "b"].map(scope => accessAudit("one", { ...first, scope })));
  assert.equal(writes.filter(w => w.status === "fulfilled").length, 1);
  assert.equal((await accessAudit("one")).revision, 1);
  assert.equal((await accessAudit("two")).scope, "");
});

import { importReport, reportHtml } from "../src/project/findings.ts";

test("ZAP imports site summaries without request data, credentials or query values", () => {
  const raw = JSON.stringify({site:[{"@name":"https://demo:secret@example.test?q=secret",alerts:[
    {name:"Check header", riskcode:"3", instances:[{request:"secret"}]},
    {name:"Check header", riskcode:3},null
  ]}]});
  const result = importReport(raw, []);
  assert.equal(result.duplicates,1);
  assert.equal(result.skipped,1);
  assert.equal(result.added[0].severity,"High");
  assert.equal(result.added[0].location,"https://example.test");
  assert.doesNotMatch(JSON.stringify(result),/secret/);
  assert.equal(importReport(raw,result.added).added.length,0);
  assert.throws(()=>importReport(raw,Array(5000).fill({})),/limit/);
});
test("reject unsafe XML before parsing",()=>{
  assert.throws(()=>importReport('<!DOCTYPE issues SYSTEM "file:///test"><issues/>',[]),/DTD/);
});
test("print report keeps multiline scope and escapes evidence and history",()=>{
  const {added}=importReport(report([result]),[]);
  added[0].evidence="</pre><script>1</script>";
  const html=reportHtml("<img>",{scope:"a\n\nb",targets:"demo",authorization:"approved",findings:added,history:[{at:"today",action:"<img>"}]});
  assert.match(html,/approved/);
  assert.match(html,/Resolved: 0/);
  assert.match(html,/&lt;script&gt;/);
  assert.doesNotMatch(html,/<script|<img/);
});

import { reviewPlan, planContext, findingContext } from "../src/project/cyber.ts";

test("Cyber plans prioritize active findings and preserve completed tasks", async () => {
  const {added}=importReport(report([result]),[]);
  const audit={revision:0,scope:"demo",targets:"demo.test",authorization:"approved",findings:added};
  const tasks=reviewPlan(audit);
  assert.match(tasks[0].label,/Critical/);
  tasks[0].done=true;
  const saved=await accessAudit("cyber",{...audit,tasks,memory:"private notes"});
  assert.deepEqual(reviewPlan(saved),[]);
  assert.equal((await accessAudit("cyber")).tasks[0].done,true);
  added[0].status="Resolved";
  assert.ok(!reviewPlan(audit).some(t=>t.label.includes("Critical")));
});

test("Cyber drafts require explicit evidence inclusion and reports omit internal memory",()=>{
  const {added}=importReport(report([result]),[]);
  const f={...added[0],cve:"CVE-2025-12345",cvss:"8.2",evidence:"terminal snippet",notes:"internal fix"};
  const audit={findings:[f],memory:"internal memory",scope:"demo",authorization:"approval data",tasks:[{label:"Verify fix",done:true}]};
  assert.doesNotMatch(findingContext(f),/terminal snippet|internal fix/);
  assert.match(findingContext(f,true),/terminal snippet/);
  assert.doesNotMatch(planContext(audit),/terminal snippet|approval data|internal fix/);
  assert.match(planContext(audit),/internal memory/);
  for(const render of [reportText,reportHtml]){
    const output=render("demo",audit);
    assert.doesNotMatch(output,/internal memory/);
    assert.match(output,/CVE-2025-12345 · CVSS 8.2/);
    assert.match(output,/\[x\] Verify fix/);
  }
});
