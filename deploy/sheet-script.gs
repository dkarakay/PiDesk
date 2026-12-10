// PiDesk's helper script, inside your Google Sheet. It does two things:
//   - Logs:  PiDesk writes everything it generated to the "Logs" tab (POST).
//   - Tasks: PiDesk reads your open Google Tasks (GET) and can tick one off (POST).
//
// Setup (once):
//  1. In your sheet: Extensions → Apps Script. Replace everything with this file.
//  2. Left side, "Services" + → "Google Tasks API" → Add.
//  3. Deploy → New deployment → type "Web app", Execute as: Me,
//     Who has access: Anyone → Deploy. Allow access when Google asks.
//  4. Choose "testTasks" in the toolbar and ▷ Run once: allow access to your tasks.
//  5. Give the web app link to PiDesk:  ssh -t pi .local/bin/pidesk-add-album
// Updating an existing deployment: Deploy → Manage deployments → ✎ (edit) →
// Version: "New version" → Deploy. The link stays the same.
//
// The link works like a password: anyone who has it can read your tasks.

function doGet(e) {
  if ((e.parameter.action || "") !== "tasks") return json({ ok: true });
  const out = [];
  const lists = Tasks.Tasklists.list({ maxResults: 20 }).items || [];
  for (const l of lists) {
    let page;
    do {
      const r = Tasks.Tasks.list(l.id, { showCompleted: false, showHidden: false, maxResults: 100, pageToken: page });
      for (const t of r.items || []) {
        if (!t.title || t.parent) continue; // skip empty rows and subtasks
        out.push({ id: t.id, list: l.id, listName: l.title, title: t.title, notes: (t.notes || "").slice(0, 200), due: t.due ? t.due.slice(0, 10) : "" });
      }
      page = r.nextPageToken;
    } while (page);
  }
  return json({ tasks: out });
}

function doPost(e) {
  const data = JSON.parse(e.postData.contents);
  if (data.action === "taskDone") {
    Tasks.Tasks.patch({ status: "completed" }, data.list, data.id);
    return json({ ok: true });
  }
  // Logs
  const book = SpreadsheetApp.getActiveSpreadsheet();
  const tab = book.getSheetByName("Logs") || book.insertSheet("Logs");
  if (tab.getLastRow() === 0) {
    tab.appendRow(data.header);
    tab.setFrozenRows(1);
  }
  if (data.rows && data.rows.length) {
    tab.getRange(tab.getLastRow() + 1, 1, data.rows.length, data.rows[0].length).setValues(data.rows);
  }
  return ContentService.createTextOutput("ok");
}

function json(v) {
  return ContentService.createTextOutput(JSON.stringify(v)).setMimeType(ContentService.MimeType.JSON);
}

// Run this once from the editor (choose "testTasks", then ▷ Run): Google asks
// for permission to read your tasks, and the log shows the first ones.
function testTasks() {
  Logger.log(doGet({ parameter: { action: "tasks" } }).getContent().slice(0, 500));
}
