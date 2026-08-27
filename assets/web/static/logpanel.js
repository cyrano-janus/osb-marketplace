// Request-Log-Panel: zeigt die letzten OSB-Aufrufe des Marketplace.
(() => {
  const MAX_ROWS = 30;
  const panel = document.getElementById('osb-log-panel');
  const table = document.getElementById('osb-log-table');
  if (!panel || !table) return;

  document.getElementById('osb-log-head').addEventListener('click', () => {
    panel.classList.toggle('collapsed');
  });

  let lastSignature = '';

  const statusClass = (status) => (status ? 's' + String(status)[0] : 'sE');

  function render(rows) {
    table.replaceChildren(...rows.map((e) => {
      const tr = document.createElement('tr');
      const time = document.createElement('td');
      time.textContent = new Date(e.time).toLocaleTimeString('de-DE');

      const label = document.createElement('td');
      if (e.cf_command) {
        const dollar = document.createElement('span');
        dollar.className = 'dollar';
        dollar.textContent = '$ ';
        label.append(dollar, document.createTextNode(e.cf_command));
      } else {
        const m = document.createElement('span');
        m.className = 'm';
        m.textContent = e.method;
        const u = document.createElement('span');
        u.className = 'u';
        u.textContent = ' ' + e.path.replace(/^https?:\/\/[^/]+/, '');
        label.append(m, u);
      }
      if (e.error) label.title = e.error;

      const status = document.createElement('td');
      status.className = statusClass(e.status);
      status.textContent = e.status || 'ERR';

      const dur = document.createElement('td');
      dur.textContent = e.duration_ms + 'ms';

      tr.append(time, label, status, dur);
      return tr;
    }));
  }

  async function refresh() {
    const { ok, data } = await api('/api/requests');
    if (!ok || !Array.isArray(data)) return;
    const rows = data.slice(-MAX_ROWS).reverse();
    // Nur neu zeichnen, wenn sich wirklich etwas geändert hat.
    const signature = rows.length + '|' + (rows[0] ? rows[0].time + rows[0].path + rows[0].status : '');
    if (signature === lastSignature) return;
    lastSignature = signature;
    render(rows);
  }

  refresh();
  setInterval(() => {
    if (document.visibilityState === 'visible') refresh();
  }, 2000);
})();
