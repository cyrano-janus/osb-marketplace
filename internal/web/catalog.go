package web

import "html/template"

// svcColor gibt eine Akzentfarbe pro Service-Name (konsistent via FNV-Hash).
func svcColor(name string) string {
	h := 2166136261
	for _, b := range []byte(name) {
		h ^= int(b)
		h *= 16777619
	}
	palette := []string{
		"#2563eb", "#059669", "#d97706", "#dc2626",
		"#7c3aed", "#db2777", "#0891b2", "#ca8a04",
		"#4f46e5", "#16a34a", "#ea580c", "#9333ea",
	}
	return palette[uint32(h)%uint32(len(palette))]
}

// svcLogo gibt ein SVG-Logo pro Service-Name (case-insensitive).
func svcLogo(name string) template.HTML {
	switch {
	case contains(name, "postgresql", "postgres", "cnpg"):
		return svgLogo("PostgreSQL", "#336791")
	case contains(name, "redis"):
		return svgLogo("Redis", "#E2042C")
	case contains(name, "rabbitmq", "rabbit"):
		return svgLogo("RabbitMQ", "#FF6600")
	case contains(name, "valkey"):
		return svgLogo("Valkey", "#FF6600")
	case contains(name, "redpanda"):
		return svgLogo("Redpanda", "#FF6600")
	case contains(name, "minio"):
		return svgLogo("MinIO", "#C79700")
	case contains(name, "seaweed", "s3"):
		return svgLogo("SeaweedFS", "#0066CC")
	case contains(name, "mongo", "mongodb"):
		return svgLogo("MongoDB", "#47A248")
	case contains(name, "mysql"):
		return svgLogo("MySQL", "#F76707")
	case contains(name, "kafka"):
		return svgLogo("Kafka", "#231F20")
	case contains(name, "elasticsearch", "elasticsearch"):
		return svgLogo("Elasticsearch", "#FF7B00")
	case contains(name, "kibana"):
		return svgLogo("Kibana", "#FF7B00")
	case contains(name, "prometheus"):
		return svgLogo("Prometheus", "#E6522C")
	case contains(name, "grafana"):
		return svgLogo("Grafana", "#FF7B00")
	case contains(name, "zookeeper"):
		return svgLogo("ZooKeeper", "#444444")
	case contains(name, "etcd"):
		return svgLogo("etcd", "#FF6600")
	case contains(name, "nats"):
		return svgLogo("NATS", "#FF6600")
	case contains(name, "memcached"):
		return svgLogo("Memcached", "#FF6600")
	case contains(name, "cassandra"):
		return svgLogo("Cassandra", "#FF6600")
	case contains(name, "couchbase"):
		return svgLogo("Couchbase", "#FF6600")
	case contains(name, "neo4j"):
		return svgLogo("Neo4j", "#FF6600")
	case contains(name, "influxdb"):
		return svgLogo("InfluxDB", "#FF6600")
	case contains(name, "clickhouse"):
		return svgLogo("ClickHouse", "#FF6600")
	case contains(name, "trino"):
		return svgLogo("Trino", "#FF6600")
	case contains(name, "presto"):
		return svgLogo("Presto", "#FF6600")
	case contains(name, "keycloak"):
		return svgLogo("Keycloak", "#FF6600")
	case contains(name, "vault"):
		return svgLogo("Vault", "#FF6600")
	case contains(name, "consul"):
		return svgLogo("Consul", "#FF6600")
	case contains(name, "cert-manager"):
		return svgLogo("cert-manager", "#FF6600")
	case contains(name, "kubernetes", "k8s"):
		return svgLogo("Kubernetes", "#326CE5")
	default:
		return svgLogo(name, "6B7280")
	}
}

func svgLogo(label, color string) template.HTML {
	return template.HTML(`<svg width="28" height="28" viewBox="0 0 32 32" fill="none" xmlns="http://www.w3.org/2000/svg">
  <rect width="32" height="32" rx="8" fill="` + color + `"/>
  <text x="16" y="21" text-anchor="middle" font-family="system-ui,sans-serif" font-size="13" font-weight="700" fill="#fff">` + truncate(label, 4) + `</text>
</svg>`)
}

func contains(s string, substrs ...string) bool {
	for _, sub := range substrs {
		if len(sub) > 0 && len(s) >= len(sub) {
			for i := 0; i <= len(s)-len(sub); i++ {
				if s[i:i+len(sub)] == sub {
					return true
				}
			}
		}
	}
	return false
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}