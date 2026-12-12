package detect

import (
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// ServiceKind describes a backing service womm knows how to run locally.
type ServiceKind struct {
	Kind  string
	Name  string // display name
	Image string // default image for generated compose files
	Port  int
	Env   [][2]string // local-development-only defaults for the container
	// Command overrides the image command when the image needs one.
	Command string
}

// ServiceKinds is ordered for stable output.
var ServiceKinds = []ServiceKind{
	{Kind: "postgres", Name: "PostgreSQL", Image: "postgres:16-alpine", Port: 5432, Env: [][2]string{{"POSTGRES_USER", "postgres"}, {"POSTGRES_PASSWORD", "postgres"}, {"POSTGRES_DB", "app"}}},
	{Kind: "mysql", Name: "MySQL", Image: "mysql:8.4", Port: 3306, Env: [][2]string{{"MYSQL_ALLOW_EMPTY_PASSWORD", "yes"}, {"MYSQL_DATABASE", "app"}}},
	{Kind: "redis", Name: "Redis", Image: "redis:7-alpine", Port: 6379},
	{Kind: "mongodb", Name: "MongoDB", Image: "mongo:7", Port: 27017},
	{Kind: "rabbitmq", Name: "RabbitMQ", Image: "rabbitmq:3-management", Port: 5672},
	{Kind: "kafka", Name: "Kafka", Image: "apache/kafka:3.8.0", Port: 9092},
	{Kind: "zookeeper", Name: "ZooKeeper", Image: "zookeeper:3.9", Port: 2181},
	{Kind: "elasticsearch", Name: "Elasticsearch", Image: "docker.elastic.co/elasticsearch/elasticsearch:8.15.0", Port: 9200, Env: [][2]string{{"discovery.type", "single-node"}, {"xpack.security.enabled", "false"}, {"ES_JAVA_OPTS", "-Xms512m -Xmx512m"}}},
	{Kind: "memcached", Name: "Memcached", Image: "memcached:1.6-alpine", Port: 11211},
	{Kind: "minio", Name: "MinIO (S3)", Image: "minio/minio:latest", Port: 9000, Command: "server /data --console-address :9001"},
	{Kind: "localstack", Name: "LocalStack (AWS)", Image: "localstack/localstack:3", Port: 4566},
	{Kind: "nats", Name: "NATS", Image: "nats:2", Port: 4222},
	{Kind: "smtp", Name: "SMTP catcher", Image: "axllent/mailpit:latest", Port: 1025},
	{Kind: "clickhouse", Name: "ClickHouse", Image: "clickhouse/clickhouse-server:24.8", Port: 8123},
	{Kind: "cassandra", Name: "Cassandra", Image: "cassandra:4.1", Port: 9042},
	{Kind: "neo4j", Name: "Neo4j", Image: "neo4j:5", Port: 7687, Env: [][2]string{{"NEO4J_AUTH", "none"}}},
	{Kind: "dynamodb", Name: "DynamoDB Local", Image: "amazon/dynamodb-local:latest", Port: 8000},
	{Kind: "mssql", Name: "SQL Server", Image: "mcr.microsoft.com/mssql/server:2022-latest", Port: 1433, Env: [][2]string{{"ACCEPT_EULA", "Y"}, {"MSSQL_SA_PASSWORD", "LocalDev_Passw0rd"}}},
	{Kind: "couchdb", Name: "CouchDB", Image: "couchdb:3", Port: 5984},
	{Kind: "influxdb", Name: "InfluxDB", Image: "influxdb:2", Port: 8086},
	{Kind: "meilisearch", Name: "Meilisearch", Image: "getmeili/meilisearch:v1.10", Port: 7700},
	{Kind: "typesense", Name: "Typesense", Image: "typesense/typesense:27.1", Port: 8108},
	{Kind: "qdrant", Name: "Qdrant", Image: "qdrant/qdrant:latest", Port: 6333},
	{Kind: "temporal", Name: "Temporal", Image: "temporalio/auto-setup:latest", Port: 7233},
	{Kind: "keycloak", Name: "Keycloak", Image: "quay.io/keycloak/keycloak:25.0", Port: 8080, Command: "start-dev"},
	{Kind: "azurite", Name: "Azurite (Azure Storage)", Image: "mcr.microsoft.com/azure-storage/azurite", Port: 10000},
	{Kind: "sql", Name: "SQL database (engine unknown)"},
}

// KindInfo returns the ServiceKind for a kind id.
func KindInfo(kind string) ServiceKind {
	for _, k := range ServiceKinds {
		if k.Kind == kind {
			return k
		}
	}
	return ServiceKind{Kind: kind, Name: kind}
}

var imageKinds = map[string]string{
	"postgres": "postgres", "postgresql": "postgres", "postgis": "postgres", "timescaledb": "postgres", "timescaledb-ha": "postgres", "pgvector": "postgres",
	"mysql": "mysql", "mariadb": "mysql", "percona": "mysql", "percona-server": "mysql",
	"redis": "redis", "redis-stack": "redis", "redis-stack-server": "redis", "valkey": "redis", "keydb": "redis", "dragonfly": "redis",
	"mongo": "mongodb", "mongodb": "mongodb", "mongodb-community-server": "mongodb",
	"rabbitmq": "rabbitmq", "kafka": "kafka", "cp-kafka": "kafka", "redpanda": "kafka", "zookeeper": "zookeeper", "cp-zookeeper": "zookeeper",
	"elasticsearch": "elasticsearch", "opensearch": "elasticsearch", "memcached": "memcached", "minio": "minio",
	"localstack": "localstack", "nats": "nats", "mailhog": "smtp", "mailpit": "smtp", "maildev": "smtp",
	"clickhouse-server": "clickhouse", "clickhouse": "clickhouse", "cassandra": "cassandra", "scylla": "cassandra",
	"neo4j": "neo4j", "dynamodb-local": "dynamodb", "server": "", "couchdb": "couchdb", "influxdb": "influxdb",
	"meilisearch": "meilisearch", "typesense": "typesense", "qdrant": "qdrant", "auto-setup": "temporal",
	"keycloak": "keycloak", "azurite": "azurite", "azure-sql-edge": "mssql",
}

// serviceForImage classifies a container image.
func serviceForImage(img string) (string, int) {
	repo, _ := splitImage(img)
	if strings.Contains(repo, "mssql") {
		return "mssql", 1433
	}
	kind := imageKinds[path.Base(repo)]
	if kind == "" {
		return "", 0
	}
	return kind, KindInfo(kind).Port
}

func (p *Project) service(kind string) *Service {
	for _, s := range p.Services {
		if s.Kind == kind {
			return s
		}
	}
	s := &Service{Kind: kind}
	p.Services = append(p.Services, s)
	return s
}

func appendSource(list []Source, s Source) []Source {
	for _, x := range list {
		if x.File == s.File && x.Line == s.Line {
			return list
		}
	}
	if len(list) >= 12 {
		return list
	}
	return append(list, s)
}

// ---- dependency-based service inference -----------------------------------

var npmServiceDeps = map[string]string{
	"pg": "postgres", "postgres": "postgres", "pg-promise": "postgres", "slonik": "postgres",
	"mysql": "mysql", "mysql2": "mysql", "mariadb": "mysql",
	"redis": "redis", "ioredis": "redis", "bull": "redis", "bullmq": "redis", "@redis/client": "redis",
	"mongodb": "mongodb", "mongoose": "mongodb", "amqplib": "rabbitmq", "amqp-connection-manager": "rabbitmq",
	"kafkajs": "kafka", "@confluentinc/kafka-javascript": "kafka", "@elastic/elasticsearch": "elasticsearch",
	"@opensearch-project/opensearch": "elasticsearch", "memjs": "memcached", "memcached": "memcached", "nats": "nats",
	"@clickhouse/client": "clickhouse", "cassandra-driver": "cassandra", "neo4j-driver": "neo4j", "tedious": "mssql", "mssql": "mssql",
	"meilisearch": "meilisearch", "typesense": "typesense", "@temporalio/client": "temporal",
}

var pyServiceDeps = map[string]string{
	"psycopg2": "postgres", "psycopg2-binary": "postgres", "psycopg": "postgres", "asyncpg": "postgres", "pg8000": "postgres",
	"mysqlclient": "mysql", "pymysql": "mysql", "aiomysql": "mysql", "mysql-connector-python": "mysql",
	"redis": "redis", "aioredis": "redis", "rq": "redis", "django-redis": "redis",
	"pymongo": "mongodb", "motor": "mongodb", "mongoengine": "mongodb", "beanie": "mongodb",
	"pika": "rabbitmq", "aio-pika": "rabbitmq", "kafka-python": "kafka", "confluent-kafka": "kafka", "aiokafka": "kafka",
	"elasticsearch": "elasticsearch", "opensearch-py": "elasticsearch", "pymemcache": "memcached", "python-memcached": "memcached",
	"clickhouse-driver": "clickhouse", "clickhouse-connect": "clickhouse", "cassandra-driver": "cassandra", "neo4j": "neo4j",
	"pyodbc": "mssql", "pymssql": "mssql", "nats-py": "nats", "temporalio": "temporal", "qdrant-client": "qdrant",
}

var goServiceDeps = map[string]string{
	"github.com/lib/pq": "postgres", "github.com/jackc/pgx": "postgres", "github.com/go-pg/pg": "postgres", "gorm.io/driver/postgres": "postgres",
	"github.com/go-sql-driver/mysql": "mysql", "gorm.io/driver/mysql": "mysql",
	"github.com/redis/go-redis": "redis", "github.com/go-redis/redis": "redis", "github.com/gomodule/redigo": "redis", "github.com/redis/rueidis": "redis",
	"go.mongodb.org/mongo-driver": "mongodb", "github.com/rabbitmq/amqp091-go": "rabbitmq", "github.com/streadway/amqp": "rabbitmq",
	"github.com/segmentio/kafka-go": "kafka", "github.com/ibm/sarama": "kafka", "github.com/shopify/sarama": "kafka",
	"github.com/confluentinc/confluent-kafka-go": "kafka", "github.com/twmb/franz-go": "kafka",
	"github.com/elastic/go-elasticsearch": "elasticsearch", "github.com/olivere/elastic": "elasticsearch",
	"github.com/nats-io/nats.go": "nats", "github.com/clickhouse/clickhouse-go": "clickhouse", "github.com/gocql/gocql": "cassandra",
	"github.com/bradfitz/gomemcache": "memcached", "github.com/microsoft/go-mssqldb": "mssql", "github.com/denisenkom/go-mssqldb": "mssql",
	"go.temporal.io/sdk": "temporal", "github.com/minio/minio-go": "minio",
}

var rubyServiceDeps = map[string]string{
	"pg": "postgres", "mysql2": "mysql", "trilogy": "mysql", "redis": "redis", "sidekiq": "redis", "resque": "redis",
	"mongoid": "mongodb", "mongo": "mongodb", "bunny": "rabbitmq", "sneakers": "rabbitmq", "ruby-kafka": "kafka",
	"rdkafka": "kafka", "karafka": "kafka", "elasticsearch": "elasticsearch", "searchkick": "elasticsearch", "dalli": "memcached",
	"activerecord-sqlserver-adapter": "mssql",
}

var rustServiceDeps = map[string]string{
	"tokio-postgres": "postgres", "postgres": "postgres", "deadpool-postgres": "postgres", "mysql": "mysql", "mysql_async": "mysql",
	"redis": "redis", "deadpool-redis": "redis", "fred": "redis", "mongodb": "mongodb", "lapin": "rabbitmq", "rdkafka": "kafka",
	"elasticsearch": "elasticsearch", "async-nats": "nats", "clickhouse": "clickhouse", "scylla": "cassandra", "tiberius": "mssql",
}

var elixirServiceDeps = map[string]string{
	"postgrex": "postgres", "myxql": "mysql", "tds": "mssql", "ecto_ch": "clickhouse", "ch": "clickhouse", "clickhousex": "clickhouse",
	"redix": "redis", "amqp": "rabbitmq", "broadway_rabbitmq": "rabbitmq", "brod": "kafka", "kafka_ex": "kafka", "broadway_kafka": "kafka",
	"mongodb_driver": "mongodb", "elasticsearch": "elasticsearch", "snap": "elasticsearch", "gnat": "nats",
}

var phpServiceDeps = map[string]string{
	"predis/predis": "redis", "php-amqplib/php-amqplib": "rabbitmq", "mongodb/mongodb": "mongodb",
	"elasticsearch/elasticsearch": "elasticsearch",
}

// jvmServiceMarkers are substrings of pom.xml / build.gradle.
var jvmServiceMarkers = map[string]string{
	"org.postgresql": "postgres", "<artifactId>postgresql</artifactId>": "postgres", "mysql-connector": "mysql", "mariadb-java-client": "mysql",
	"spring-boot-starter-data-redis": "redis", "jedis": "redis", "lettuce-core": "redis", "redisson": "redis",
	"spring-boot-starter-data-mongodb": "mongodb", "mongodb-driver": "mongodb", "spring-boot-starter-amqp": "rabbitmq",
	"spring-kafka": "kafka", "kafka-clients": "kafka", "spring-boot-starter-data-elasticsearch": "elasticsearch",
	"elasticsearch-java": "elasticsearch", "mssql-jdbc": "mssql", "spring-boot-starter-data-cassandra": "cassandra",
}

func (p *Project) inferServicesFromDeps() {
	add := func(kind, file, dep string) {
		s := p.service(kind)
		s.Evidence = appendSource(s.Evidence, Source{File: file, Note: "dependency " + dep})
	}
	check := func(deps map[string]bool, table map[string]string, file string, prefix bool) {
		names := make([]string, 0, len(deps))
		for d := range deps {
			names = append(names, d)
		}
		sort.Strings(names)
		for _, d := range names {
			ld := strings.ToLower(d)
			if k, ok := table[ld]; ok {
				add(k, file, d)
				continue
			}
			if prefix {
				for pfx, k := range table {
					if strings.HasPrefix(ld, pfx+"/") {
						add(k, file, d)
						break
					}
				}
			}
		}
	}
	check(p.Deps.NPM, npmServiceDeps, "package.json", false)
	check(p.Deps.Python, pyServiceDeps, pythonManifest(p), false)
	check(p.Deps.Go, goServiceDeps, "go.mod", true)
	check(p.Deps.Ruby, rubyServiceDeps, "Gemfile", false)
	check(p.Deps.Rust, rustServiceDeps, "Cargo.toml", false)
	check(p.Deps.PHP, phpServiceDeps, "composer.json", false)
	check(p.Deps.Elixir, elixirServiceDeps, "mix.exs", false)
	for _, f := range p.filesNamed(func(b string) bool {
		return b == "pom.xml" || b == "build.gradle" || b == "build.gradle.kts"
	}, 3) {
		if c, ok := p.read(f); ok {
			for marker, kind := range jvmServiceMarkers {
				if ln := lineOf(c, marker, 1); ln > 0 {
					s := p.service(kind)
					s.Evidence = appendSource(s.Evidence, Source{File: f, Line: ln, Note: "dependency"})
				}
			}
		}
	}
	// Prisma schema / Rails database.yml
	for _, f := range p.filesNamed(named("schema.prisma"), 4) {
		if c, ok := p.read(f); ok {
			if m := regexp.MustCompile(`provider\s*=\s*"(postgresql|mysql|mongodb|sqlserver|cockroachdb)"`).FindStringSubmatch(c); m != nil {
				kind := map[string]string{"postgresql": "postgres", "cockroachdb": "postgres", "mysql": "mysql", "mongodb": "mongodb", "sqlserver": "mssql"}[m[1]]
				s := p.service(kind)
				s.Evidence = appendSource(s.Evidence, Source{File: f, Line: lineOf(c, m[0], 1), Note: "prisma datasource"})
			}
		}
	}
	if c, ok := p.read("config/database.yml"); ok {
		if m := regexp.MustCompile(`adapter:\s*(postgresql|postgis|mysql2|trilogy|sqlserver)`).FindStringSubmatch(c); m != nil {
			kind := map[string]string{"postgresql": "postgres", "postgis": "postgres", "mysql2": "mysql", "trilogy": "mysql", "sqlserver": "mssql"}[m[1]]
			s := p.service(kind)
			s.Evidence = appendSource(s.Evidence, Source{File: "config/database.yml", Line: lineOf(c, m[0], 1), Note: "rails adapter"})
		}
	}
}

func pythonManifest(p *Project) string {
	for _, f := range []string{"pyproject.toml", "requirements.txt", "Pipfile", "setup.py"} {
		if p.has(f) {
			return f
		}
	}
	return "python dependencies"
}

// ---- connection strings and localhost ports in code/config ----------------

var (
	connSchemeRe = regexp.MustCompile(`\b(postgres(?:ql)?|mysql|mariadb|rediss?|mongodb(?:\+srv)?|amqps?|nats|clickhouse|neo4j|bolt)://`)
	jdbcRe       = regexp.MustCompile(`jdbc:(postgresql|mysql|mariadb|sqlserver)`)
	djangoDBRe   = regexp.MustCompile(`django\.db\.backends\.(postgresql|postgresql_psycopg2|mysql)`)
	localPortRe  = regexp.MustCompile(`(?:localhost|127\.0\.0\.1|0\.0\.0\.0):(\d{4,5})\b`)
)

var schemeKinds = map[string]string{
	"postgres": "postgres", "postgresql": "postgres", "mysql": "mysql", "mariadb": "mysql", "redis": "redis", "rediss": "redis",
	"mongodb": "mongodb", "mongodb+srv": "mongodb", "amqp": "rabbitmq", "amqps": "rabbitmq", "nats": "nats",
	"clickhouse": "clickhouse", "neo4j": "neo4j", "bolt": "neo4j", "sqlserver": "mssql", "postgresql_psycopg2": "postgres",
}

var portKinds = map[int]string{
	5432: "postgres", 3306: "mysql", 6379: "redis", 27017: "mongodb", 5672: "rabbitmq", 9092: "kafka",
	9200: "elasticsearch", 11211: "memcached", 4222: "nats", 8123: "clickhouse", 9042: "cassandra", 7687: "neo4j", 4566: "localstack",
}

// scanServiceRefs looks at one code/config line. Only the service kind and
// the location are recorded, never the matched text (it may hold creds).
func (p *Project) scanServiceRefs(line, file string, ln int) {
	found := func(kind, note string) {
		s := p.service(kind)
		s.Evidence = appendSource(s.Evidence, Source{File: file, Line: ln, Note: note})
	}
	for _, m := range connSchemeRe.FindAllStringSubmatch(line, 3) {
		found(schemeKinds[m[1]], m[1]+":// URL")
	}
	for _, m := range jdbcRe.FindAllStringSubmatch(line, 2) {
		found(schemeKinds[m[1]], "jdbc URL")
	}
	if m := djangoDBRe.FindStringSubmatch(line); m != nil {
		found(schemeKinds[m[1]], "django ENGINE")
	}
	for _, m := range localPortRe.FindAllStringSubmatch(line, 3) {
		port, _ := strconv.Atoi(m[1])
		if kind, ok := portKinds[port]; ok {
			found(kind, "localhost:"+m[1])
		}
	}
}

// envServiceKinds infers services from environment variable names.
var envServiceTokens = []struct{ token, kind string }{
	{"POSTGRES", "postgres"}, {"PGHOST", "postgres"}, {"PGUSER", "postgres"}, {"PGDATABASE", "postgres"}, {"PGPASSWORD", "postgres"}, {"PGPORT", "postgres"},
	{"MYSQL", "mysql"}, {"MARIADB", "mysql"}, {"REDIS", "redis"}, {"MONGO", "mongodb"}, {"RABBIT", "rabbitmq"}, {"AMQP", "rabbitmq"},
	{"KAFKA", "kafka"}, {"ELASTICSEARCH", "elasticsearch"}, {"OPENSEARCH", "elasticsearch"}, {"MEMCACHE", "memcached"},
	{"NATS_", "nats"}, {"CLICKHOUSE", "clickhouse"}, {"CASSANDRA", "cassandra"}, {"NEO4J", "neo4j"}, {"MINIO", "minio"},
	{"LOCALSTACK", "localstack"}, {"MEILI", "meilisearch"}, {"TYPESENSE", "typesense"}, {"QDRANT", "qdrant"}, {"TEMPORAL", "temporal"},
	{"MSSQL", "mssql"}, {"SMTP_HOST", "smtp"},
}

func (p *Project) inferServicesFromEnv() {
	names := make([]string, 0, len(p.Env.Used))
	for n := range p.Env.Used {
		names = append(names, n)
	}
	sort.Strings(names)
	generic := []string{}
	for _, n := range names {
		matched := false
		for _, t := range envServiceTokens {
			if strings.Contains(n, t.token) {
				s := p.service(t.kind)
				src := p.Env.Used[n][0]
				src.Note = "env " + n
				s.Evidence = appendSource(s.Evidence, src)
				matched = true
				break
			}
		}
		if !matched && (n == "DATABASE_URL" || n == "DB_HOST" || n == "DB_URL" || n == "DB_CONNECTION_STRING" || n == "SQLALCHEMY_DATABASE_URI" || n == "JDBC_DATABASE_URL") {
			generic = append(generic, n)
		}
	}
	if len(generic) == 0 {
		return
	}
	// attach generic database variables to the single SQL engine we know of
	var sql []*Service
	for _, s := range p.Services {
		if s.Kind == "postgres" || s.Kind == "mysql" || s.Kind == "mssql" {
			sql = append(sql, s)
		}
	}
	target := p.service("sql")
	if len(sql) == 1 {
		target = sql[0]
	}
	for _, n := range generic {
		src := p.Env.Used[n][0]
		src.Note = "env " + n
		target.Evidence = appendSource(target.Evidence, src)
	}
}

// finalizeServices drops the generic "sql" bucket when a concrete engine
// exists and sorts services in catalog order.
func (p *Project) finalizeServices() {
	var concrete bool
	for _, s := range p.Services {
		if s.Kind == "postgres" || s.Kind == "mysql" || s.Kind == "mssql" {
			concrete = true
		}
	}
	out := p.Services[:0]
	for _, s := range p.Services {
		if s.Kind == "sql" && (concrete || len(s.Evidence) == 0) {
			continue
		}
		if s.Kind == "" {
			continue
		}
		if s.Image == "" {
			s.Image = KindInfo(s.Kind).Image
		}
		if s.Port == 0 {
			s.Port = KindInfo(s.Kind).Port
		}
		out = append(out, s)
	}
	// confidence from distinct kinds of evidence; CI services alone are not
	// proof the app needs it locally (test matrices cover optional backends)
	scores := map[*Service]int{}
	for _, s := range out {
		kinds := map[string]bool{}
		strong := s.Compose != ""
		for _, e := range s.Evidence {
			switch {
			case strings.HasPrefix(e.Note, "compose service"):
				strong = true
			case e.Note == "prisma datasource" || e.Note == "rails adapter" || e.Note == "django ENGINE":
				strong = true
			case strings.HasPrefix(e.Note, "dependency"):
				kinds["dep"] = true
			case strings.HasPrefix(e.Note, "env "):
				kinds["env"] = true
			case strings.HasPrefix(e.Note, "CI "):
			default:
				kinds["ref"] = true
			}
		}
		scores[s] = len(kinds)
		if strong {
			scores[s] += 10
		}
		s.Confidence = "low"
		if scores[s] >= 2 {
			s.Confidence = "high"
		}
	}
	// several SQL engines usually means "pick one": keep the best supported
	var best *Service
	for _, s := range out {
		if (s.Kind == "postgres" || s.Kind == "mysql" || s.Kind == "mssql") && s.Confidence == "high" {
			if best == nil || scores[s] > scores[best] || scores[s] == scores[best] && len(s.Evidence) > len(best.Evidence) {
				best = s
			}
		}
	}
	for _, s := range out {
		if best != nil && s != best && (s.Kind == "postgres" || s.Kind == "mysql" || s.Kind == "mssql") && s.Compose == "" {
			s.Confidence = "alternative"
		}
	}
	order := map[string]int{}
	for i, k := range ServiceKinds {
		order[k.Kind] = i
	}
	sort.SliceStable(out, func(i, j int) bool { return order[out[i].Kind] < order[out[j].Kind] })
	p.Services = out
}
