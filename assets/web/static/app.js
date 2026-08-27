// Gemeinsame Helfer aller Seiten (wird als erstes Script geladen).

// api ruft die Marketplace-API und liefert Status plus dekodierten Body.
// Fehlerantworten ohne JSON-Body werden zu {error: "<status>"} normalisiert.
async function api(path, opts = {}) {
  let resp;
  try {
    resp = await fetch(path, opts);
  } catch (e) {
    return { ok: false, status: 0, data: { error: 'Marketplace nicht erreichbar: ' + e.message } };
  }
  let data = {};
  if (resp.status !== 204) {
    data = await resp.json().catch(() => ({}));
  }
  if (!resp.ok && !data.error) data.error = 'HTTP ' + resp.status;
  return { ok: resp.ok, status: resp.status, data };
}

// postJSON schickt einen JSON-Body per POST.
function postJSON(path, body) {
  return api(path, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body || {}),
  });
}

// onAction bindet einen Handler per Event-Delegation an [data-act="<name>"].
function onAction(name, handler) {
  document.addEventListener('click', (ev) => {
    const el = ev.target.closest(`[data-act="${name}"]`);
    if (!el) return;
    ev.preventDefault();
    handler(el.dataset, el);
  });
}

// setBusy sperrt einen Button während eines laufenden Requests.
async function setBusy(el, fn) {
  if (el) el.disabled = true;
  try {
    return await fn();
  } finally {
    if (el) el.disabled = false;
  }
}
