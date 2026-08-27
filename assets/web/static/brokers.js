// Startseite: Broker registrieren und entfernen.
(() => {
  const form = document.getElementById('reg-form');
  const msg = document.getElementById('reg-msg');

  form?.addEventListener('submit', async (ev) => {
    ev.preventDefault();
    const button = form.querySelector('button');
    await setBusy(button, async () => {
      msg.textContent = '⏳ Catalog-Healthcheck …';
      const { ok, data } = await postJSON('/api/brokers', Object.fromEntries(new FormData(form)));
      msg.textContent = ok ? '✅ Registriert (Catalog OK)' : '❌ ' + data.error;
      if (ok) location.reload();
    });
  });

  onAction('remove-broker', async ({ id, name }, el) => {
    if (!confirm(`Broker "${name}" entfernen?`)) return;
    await setBusy(el, async () => {
      const { ok, data } = await api(`/api/brokers/${encodeURIComponent(id)}`, { method: 'DELETE' });
      if (ok) location.reload();
      else alert('❌ ' + data.error);
    });
  });
})();
