// PiDesk → Google Sheet "Logs" tab.
// In your sheet: Extensions → Apps Script, replace everything with this,
// then Deploy → New deployment → type "Web app",
// Execute as: Me, Who has access: Anyone → Deploy → copy the web app URL
// and give it to PiDesk with:  ssh -t pi .local/bin/pidesk-add-album
function doPost(e) {
  const data = JSON.parse(e.postData.contents);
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
