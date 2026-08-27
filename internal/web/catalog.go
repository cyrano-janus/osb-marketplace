package web

import (
	"hash/fnv"
	"html/template"
	"strings"
)

var palette = []string{
	"#2563eb", "#059669", "#d97706", "#dc2626",
	"#7c3aed", "#db2777", "#0891b2", "#ca8a04",
	"#4f46e5", "#16a34a", "#ea580c", "#9333ea",
}

// svcColor gibt eine Akzentfarbe pro Service-Name (konsistent via FNV-Hash).
func svcColor(name string) string {
	h := fnv.New32a()
	_, _ = h.Write([]byte(name))
	return palette[h.Sum32()%uint32(len(palette))]
}

// knownLogos ordnet Namensfragmente (kleingeschrieben) Logo-Label und Markenfarbe zu.
// Die Reihenfolge entscheidet: der erste Treffer gewinnt.
var knownLogos = []struct {
	match []string
	label string
	color string
}{
	{[]string{"postgresql", "postgres", "cnpg"}, "PostgreSQL", "#336791"},
	{[]string{"redis"}, "Redis", "#E2042C"},
	{[]string{"rabbitmq", "rabbit", "amqp"}, "RabbitMQ", "#FF6600"},
	{[]string{"valkey"}, "Valkey", "#1B78C2"},
	{[]string{"redpanda"}, "Redpanda", "#E14225"},
	{[]string{"minio"}, "MinIO", "#C79700"},
	{[]string{"seaweed", "s3"}, "SeaweedFS", "#0066CC"},
	{[]string{"mongodb", "mongo"}, "MongoDB", "#47A248"},
	{[]string{"mysql", "mariadb"}, "MySQL", "#F76707"},
	{[]string{"kafka"}, "Kafka", "#231F20"},
	{[]string{"elasticsearch", "opensearch"}, "Elasticsearch", "#FF7B00"},
	{[]string{"kibana"}, "Kibana", "#00BFB3"},
	{[]string{"prometheus"}, "Prometheus", "#E6522C"},
	{[]string{"grafana"}, "Grafana", "#F46800"},
	{[]string{"zookeeper"}, "ZooKeeper", "#444444"},
	{[]string{"etcd"}, "etcd", "#419EDA"},
	{[]string{"nats"}, "NATS", "#27AAE1"},
	{[]string{"memcached"}, "Memcached", "#288D82"},
	{[]string{"cassandra"}, "Cassandra", "#1287B1"},
	{[]string{"couchbase"}, "Couchbase", "#EA2328"},
	{[]string{"neo4j"}, "Neo4j", "#008CC1"},
	{[]string{"influxdb"}, "InfluxDB", "#22ADF6"},
	{[]string{"clickhouse"}, "ClickHouse", "#FFCC01"},
	{[]string{"trino"}, "Trino", "#DD00A1"},
	{[]string{"presto"}, "Presto", "#5890FF"},
	{[]string{"keycloak"}, "Keycloak", "#008AAA"},
	{[]string{"vault"}, "Vault", "#FFD814"},
	{[]string{"consul"}, "Consul", "#E03875"},
	{[]string{"cert-manager"}, "cert-manager", "#326CE5"},
	{[]string{"kubernetes", "k8s"}, "Kubernetes", "#326CE5"},
}

// svcLogo gibt ein SVG-Logo pro Service-Name (case-insensitive); unbekannte
// Services bekommen ein neutrales Kürzel-Badge.
func svcLogo(name string) template.HTML {
	lower := strings.ToLower(name)
	for _, l := range knownLogos {
		for _, m := range l.match {
			if strings.Contains(lower, m) {
				return svgLogo(l.label, l.color)
			}
		}
	}
	return svgLogo(name, "#6B7280")
}

func svgLogo(label, color string) template.HTML {
	return template.HTML(`<svg width="28" height="28" viewBox="0 0 32 32" fill="none" xmlns="http://www.w3.org/2000/svg" role="img" aria-label="` +
		template.HTMLEscapeString(label) + `">
  <rect width="32" height="32" rx="8" fill="` + template.HTMLEscapeString(color) + `"/>
  <text x="16" y="21" text-anchor="middle" font-family="system-ui,sans-serif" font-size="13" font-weight="700" fill="#fff">` +
		template.HTMLEscapeString(truncate(label, 4)) + `</text>
</svg>`)
}

// truncate kürzt auf n Zeichen (runen-sicher, damit kein UTF-8 zerschnitten wird).
func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}
