// Instances-Seite: Status-Polling, Bind/Unbind, Deprovision, Connect-Dialog.
(() => {
  const TERMINAL = ['succeeded', 'failed', 'unknown', 'gone'];
  const POLL_MS = 5000;

  const stateEls = () => Array.from(document.querySelectorAll('.state[data-id]'));
  const isTerminal = (s) => TERMINAL.includes((s || '').trim());

  function applyState(id, state) {
    const el = document.querySelector(`.state[data-id="${CSS.escape(id)}"]`);
    if (!el) return;
    el.textContent = state;
    el.className = 'state st-' + String(state || '').replace(/\s+/g, '-');
  }

  async function poll(id) {
    const { ok, status, data } = await api(`/api/instances/${encodeURIComponent(id)}/poll`, { method: 'POST' });
    if (!ok && status === 410) {
      // Broker kennt die Instanz nicht mehr; der Server hat sie ausgetragen.
      applyState(id, 'gone');
      return 'gone';
    }
    if (!ok) return null;
    applyState(id, data.state);
    return data.state;
  }

  // Nur Instanzen pollen, die noch nicht in einem Endzustand sind — sonst
  // erzeugt eine offene Seite Dauerlast auf dem Broker.
  async function pollPending() {
    const pending = stateEls().filter((el) => !isTerminal(el.textContent));
    if (!pending.length) return;
    await Promise.all(pending.map((el) => poll(el.dataset.id)));
  }

  onAction('poll', ({ id }, el) => setBusy(el, () => poll(id)));

  onAction('bind', async ({ id }, el) => {
    await setBusy(el, async () => {
      const { ok, data } = await postJSON(`/api/instances/${encodeURIComponent(id)}/bindings`);
      if (ok) location.reload();
      else alert('❌ ' + data.error);
    });
  });

  onAction('unbind', async ({ id, bid }, el) => {
    if (!confirm('Binding wirklich lösen?')) return;
    await setBusy(el, async () => {
      const path = `/api/instances/${encodeURIComponent(id)}/bindings/${encodeURIComponent(bid)}`;
      const { ok, status, data } = await api(path, { method: 'DELETE' });
      if (ok || status === 410) location.reload();
      else alert('❌ ' + data.error);
    });
  });

  onAction('deprovision', async ({ id }, el) => {
    if (!confirm('Instanz wirklich löschen?')) return;
    await setBusy(el, async () => {
      const { ok, status, data } = await api(`/api/instances/${encodeURIComponent(id)}`, { method: 'DELETE' });
      if (ok || status === 410) location.reload();
      else alert('❌ ' + data.error);
    });
  });

  // --- Connect-Dialog ---

  const modal = document.getElementById('connect-modal');
  const body = document.getElementById('conn-body');

  const closeConnect = () => { if (modal) modal.hidden = true; };

  onAction('close-connect', closeConnect);
  modal?.addEventListener('click', (ev) => {
    if (ev.target === modal) closeConnect();
  });
  document.addEventListener('keydown', (ev) => {
    if (ev.key === 'Escape' && modal && !modal.hidden) closeConnect();
  });

  onAction('connect', async ({ id, bid }, el) => {
    await setBusy(el, async () => {
      const path = `/api/instances/${encodeURIComponent(id)}/bindings/${encodeURIComponent(bid)}/credentials`;
      const { ok, data } = await api(path);
      if (!ok) {
        alert('❌ Credentials nicht abrufbar: ' + data.error);
        return;
      }
      const row = document.querySelector(`tr[data-id="${CSS.escape(id)}"]`);
      document.getElementById('conn-inst-name').textContent = (row && row.dataset.name) || id;
      body.replaceChildren(...renderSnippets(data.credentials || {}));
      modal.hidden = false;
    });
  });

  // snippet baut ein Label mit Copy-Button plus Code-Block (textContent, kein HTML).
  function snippet(title, text) {
    const label = document.createElement('span');
    label.className = 'conn-label';
    label.textContent = title;

    const copy = document.createElement('button');
    copy.className = 'copy-btn';
    copy.textContent = '📋 Kopieren';
    copy.addEventListener('click', async () => {
      try {
        await navigator.clipboard.writeText(text);
        copy.textContent = '✅ Kopiert';
      } catch {
        copy.textContent = '❌ Clipboard blockiert';
      }
      setTimeout(() => { copy.textContent = '📋 Kopieren'; }, 1500);
    });
    label.append(copy);

    const pre = document.createElement('pre');
    pre.className = 'conn-snippet';
    pre.textContent = text;
    return [label, pre];
  }

  // renderSnippets leitet aus den Credentials tool-fertige Befehle ab.
  function renderSnippets(c) {
    const out = [];
    const first = (...keys) => {
      for (const k of keys) {
        if (c[k] !== undefined && c[k] !== null && c[k] !== '') return String(c[k]);
      }
      return '';
    };
    const uri = first('uri', 'connection_string', 'connectionString', 'url');
    const host = first('host', 'hostname');
    let port = first('port');
    if (!port && Array.isArray(c.ports) && c.ports.length) port = String(c.ports[0]);
    const user = first('username', 'user');
    const dbname = first('database', 'db_name', 'dbname');

    if (uri) out.push(...snippet('Verbindungs-URI', uri));

    if (uri.includes('postgres') || port === '5432') {
      if (uri) {
        out.push(...snippet('psql', `psql "${uri}"`));
        out.push(...snippet('psycopg (Python)', `import psycopg\nconn = psycopg.connect("${uri}")`));
      }
      if (host && dbname) {
        out.push(...snippet('psql mit Einzelparametern', `psql -h ${host} -p ${port || 5432} -U ${user} -d ${dbname}`));
      }
    }
    if (uri.includes('redis') || uri.includes('valkey') || port === '6379') {
      out.push(...snippet('redis-cli', uri ? `redis-cli -u ${uri}` : `redis-cli -h ${host} -p ${port}`));
    }
    if (uri.includes('amqp') || port === '5672') {
      if (uri) out.push(...snippet('Python (pika)', `import pika\nconn = pika.BlockingConnection(pika.URLParameters("${uri}"))`));
      out.push(...snippet('Management-UI', 'Port 15672 des Service per port-forward freigeben und im Browser öffnen.'));
    }
    const accessKey = first('access_key', 'accessKey', 'access_key_id');
    const secretKey = first('secret_key', 'secretKey', 'secret_access_key');
    if (accessKey || secretKey) {
      out.push(...snippet('AWS CLI / s5cmd',
        `export AWS_ACCESS_KEY_ID=${accessKey}\nexport AWS_SECRET_ACCESS_KEY=${secretKey}\n# endpoint: ${first('endpoint') || host}`));
    }

    const entries = Object.entries(c);
    if (entries.length) {
      const label = document.createElement('span');
      label.className = 'conn-label';
      label.textContent = 'Alle Credential-Felder';
      const table = document.createElement('table');
      const tbody = document.createElement('tbody');
      for (const [k, v] of entries) {
        const tr = document.createElement('tr');
        const kd = document.createElement('td');
        kd.className = 'kv';
        const b = document.createElement('b');
        b.textContent = k;
        kd.append(b);
        const vd = document.createElement('td');
        vd.className = 'kv';
        vd.textContent = typeof v === 'object' ? JSON.stringify(v) : String(v);
        tr.append(kd, vd);
        tbody.append(tr);
      }
      table.append(tbody);
      out.push(label, table);
    }
    if (!out.length) {
      const p = document.createElement('p');
      p.textContent = 'Credentials leer.';
      out.push(p);
    }
    return out;
  }

  // Initial einmal pollen, danach nur solange etwas offen ist und der Tab sichtbar.
  pollPending();
  setInterval(() => {
    if (document.visibilityState === 'visible') pollPending();
  }, POLL_MS);
})();
