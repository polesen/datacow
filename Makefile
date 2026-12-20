BINARY := datacow
CMD    := ./cmd

VERSION ?= $(shell bash scripts/version.sh)

POSTGRES_HOST ?= 127.0.0.1
MYSQL_HOST    ?= 127.0.0.1
PYTHON        ?= python3

# `make test` uses the Docker Compose databases by default. Override the DSNs
# in the environment. Tests skip the
# DB-backed cases when these are unset.
TEST_POSTGRES_DSN ?= postgres://datacow:datacow@$(POSTGRES_HOST):5432/datacow?sslmode=disable
TEST_POSTGRES_TLS_DSN ?= postgres://datacow:datacow@$(POSTGRES_HOST):5433/datacow?sslmode=disable
TEST_MYSQL_DSN    ?= datacow:datacow@tcp($(MYSQL_HOST):3306)/datacow
export TEST_POSTGRES_DSN TEST_POSTGRES_TLS_DSN TEST_MYSQL_DSN

.PHONY: build test test-ac test-race run fmt fmt-check lint staticcheck doctor pstack-check verify-tui verify-cli wait-for-db seed seed-sqlite clean release

build:
	go build -ldflags "-X main.version=$(VERSION)" -o $(BINARY) $(CMD)

# make release ARGS='patch --dry-run'
release:
	bash scripts/release.sh $(ARGS)

# -p 1: the DB-backed packages share the `datacow` fixture database, so a serial
# run is the only deterministic one. In parallel, one package's DROP lands
# mid-test in another and the 10s screen waits expire.
test:
	gotestsum --format testdox -- -p 1 ./...

test-ac:
	gotestsum --format testdox -- -p 1 -run TestAC ./...

test-race:
	gotestsum --format testdox -- -race -p 1 ./...

run:
	go run -ldflags "-X main.version=$(VERSION)" $(CMD) $(ARGS)

fmt:
	gofumpt -l -w .

fmt-check:
	@out="$$(gofumpt -l .)"; if [ -n "$$out" ]; then echo "$$out"; echo "run make fmt"; exit 1; fi

lint:
	golangci-lint run ./...

staticcheck:
	staticcheck ./...

doctor:
	bash scripts/check-tooling.sh

pstack-check:
	bash scripts/check-pstack.sh

verify-tui:
	bash scripts/verify-tui.sh

verify-cli:
	bash scripts/verify-cli.sh

wait-for-db:
	@echo "Waiting for Postgres..."
	@until pg_isready -h $(POSTGRES_HOST) -U datacow -q; do sleep 1; done
	@echo "Postgres ready."
	@echo "Waiting for MySQL..."
	@until MYSQL_PWD=datacow mysqladmin ping -h $(MYSQL_HOST) -u datacow --silent 2>/dev/null; do sleep 1; done
	@echo "MySQL ready."

seed: wait-for-db
	@echo "Generating sample SQL..."
	@PYTHONPATH= $(PYTHON) scripts/generate-sample-db.py postgres > scripts/init-postgres.sql
	@PYTHONPATH= $(PYTHON) scripts/generate-sample-db.py mysql > scripts/init-mysql.sql
	@echo "Loading Postgres sample data into datacow_sample..."
	@PGPASSWORD=datacow psql -h $(POSTGRES_HOST) -U datacow -d postgres -c "DROP DATABASE IF EXISTS datacow_sample;" 2>/dev/null; \
	 PGPASSWORD=datacow psql -h $(POSTGRES_HOST) -U datacow -d postgres -c "CREATE DATABASE datacow_sample;"
	@PGPASSWORD=datacow psql -h $(POSTGRES_HOST) -U datacow -d datacow_sample -f scripts/init-postgres.sql
	@echo "Loading MySQL sample data into datacow_sample..."
	@MYSQL_PWD=root mysql -h $(MYSQL_HOST) -u root -e "DROP DATABASE IF EXISTS datacow_sample; CREATE DATABASE datacow_sample; GRANT ALL ON datacow_sample.* TO 'datacow'@'%';"
	@MYSQL_PWD=datacow mysql -h $(MYSQL_HOST) -u datacow datacow_sample < scripts/init-mysql.sql
	@$(MAKE) --no-print-directory seed-sqlite
	@echo "Sample databases ready."

seed-sqlite:
	@echo "Generating sample SQL for SQLite..."
	@mkdir -p .tmp
	@PYTHONPATH= $(PYTHON) scripts/generate-sample-db.py sqlite > scripts/init-sqlite.sql
	@echo "Loading SQLite sample data into .tmp/datacow_sample.db..."
	@rm -f .tmp/datacow_sample.db
	@$(PYTHON) -c 'import sqlite3; db = sqlite3.connect(".tmp/datacow_sample.db"); db.executescript(open("scripts/init-sqlite.sql").read()); db.commit(); db.close()'
	@echo "SQLite sample ready: .tmp/datacow_sample.db"

clean:
	rm -f $(BINARY)
