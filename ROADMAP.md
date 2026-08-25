# OSB Marketplace — Roadmap

Web-UI zum Testen beliebiger OSB-2.17-Broker unabhängig von Cloud Foundry/Korifi.
Repo: `github.com/cyrano-janus/osb-marketplace` · Go + Gin, Assets per `go:embed`, ein standalone Binary.

## Status quo (Phase 1 — ✅ abgeschlossen)

- [x] Broker-Registrierung mit Catalog-Healthcheck (`GET /v2/catalog`)
- [x] Katalog-Ansicht je Broker (Services/Pläne als Karten)
- [x] Provision synchron (`accepts_incomplete=false`) + Last-Operation-Poll
- [x] Bind/Unbind mit Credential-Anzeige, Deprovision (409-Schutz bei offenen Bindings)
- [x] go:embed — Binary läuft ohne Repo-Pfad
- [x] End-to-end verifiziert gegen echten osb-broker-go auf kind (RabbitMQ: Provision → Bind → Deprovision)

---

## Phase 2 — Async & Realismus

Ziel: Sich korrekt wie CF verhalten, auch wenn der Broker langsam antwortet.

- [ ] **Async-Provisionierung**: `PUT ?accepts_incomplete=true` senden, `202 Accepted` +
      `operation`-Token handhaben, Polling mit `operation` als Query-Param
- [ ] **Auto-Polling mit Backoff** statt Button-Klick (Interval je Instance-State, Stop bei succeeded/failed)
- [ ] **410 Gone sauber behandeln**: Instance aus Registry entfernen statt "unknown"
- [ ] **Update-PATCH**: Plan-Wechsel / Parameter-Update an den Broker durchreichen
      (beachtet Korifi-Limitation: dort wird PATCH nicht weitergeleitet — Marketplace kann es richtig)
- [ ] **Bind mit `bind_resource`** und Bindings-Liste je Instance in der UI

## Phase 3 — Parameter & Schema-Unterstützung

Ziel: Volle Nutzung der ServiceDefinition-Fähigkeiten des Brokers.

- [ ] **Plan-Schema-Formulare**: `schemas.service_instance.create.parameters` parsen und
      Formularfelder generieren (z.B. storageSize, replicas)
- [ ] **allowedParameters-Whitelist** respektieren; Validierung clientseitig vor dem Call
- [ ] Parameter-JSON-Vorschau vor Absenden ("Was geht wirklich über die Leitung?")

## Phase 4 — Persistenz & Betrieb

Ziel: Vom Testwerkzeug zum dauerhaft laufenden Dienst.

- [ ] **StateStore-Interface** (Interface existiert im Code bereits): SQLite oder JSON-File
      statt in-memory; Broker-Creds nie im Klartext auf Disk (Option: Secret-Ref)
- [ ] Multi-User light: einfache Basic Auth / Token vor der Marketplace-API
- [ ] Dockerfile (distroless) + Helm-Chart + Deployment aufs kind-Cluster
- [ ] GitHub-Actions-CI: build, vet, test, lint

## Phase 5 — Qualität & Tests

- [ ] Unit-Tests `osbclient` (httptest-Mock-Broker: 201/202-sync, 202-async, 409, 410)
- [ ] Unit-Tests `registry` (Concurrency, RemoveBroker-Guards)
- [ ] E2E-Test gegen Fake-Broker (aus /tmp/fakebroker ins Repo übernehmen → `cmd/testbroker`)
- [ ] OSB-2.17-Compliance-Checkliste als dokumentierter Testkatalog

## Phase 6 — Nice-to-have (Backlog, unverbindlich)

- [ ] Vergleichsansicht: gleicher Service auf zwei Brokern (Broker-Migration testen)
- [ ] Request-/Response-History pro Instance (Troubleshooting)
- [ ] Metrics-Endpoint (`/metrics`) für Prometheus
- [ ] Import: Broker via kubeconfig aus Cluster-Service automatisch discovering
- [ ] Export: VCAP_SERVICES-kompatibles JSON für eine Instanz (CF-Nachbildung)

---

## Bekannte offene Punkte (aus dem Live-Test 25.08.2026)

| Punkt | Status |
|---|---|
| Valkey-Operator panics (`generatePVC`, nil map bei leerem storage) | zurückgestellt; prüfen ob Image v9 älteres Template rendert als Definition im Repo |
| Port-Forward bricht ab → Registry leer nach Neustart | Phase 4 (Persistenz) adressiert das |
