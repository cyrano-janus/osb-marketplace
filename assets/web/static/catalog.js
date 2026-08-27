// Katalog-Seite eines Brokers: Instanz provisionieren.
(() => {
  const brokerID = location.pathname.split('/')[2];

  onAction('provision', async ({ service, plan }, el) => {
    const input = document.getElementById('pname-' + plan);
    const name = input && input.value.trim() ? input.value.trim() : null;
    await setBusy(el, async () => {
      const path = `/api/brokers/${encodeURIComponent(brokerID)}/services/${encodeURIComponent(service)}` +
                   `/plans/${encodeURIComponent(plan)}/instances`;
      const { ok, data } = await postJSON(path, { name });
      if (!ok) {
        alert('❌ ' + data.error);
        return;
      }
      if (input) input.value = '';
      if (confirm(`✅ Instanz ${data.name || data.id} angelegt (${data.state}).\nZur Instances-Seite wechseln?`)) {
        location.href = '/instances';
      }
    });
  });
})();
