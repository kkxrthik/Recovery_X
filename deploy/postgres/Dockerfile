FROM postgres:15-bookworm

# Install pgBackRest, curl, jq, procps for archive and replication management
RUN apt-get update && apt-get install -y --no-install-recommends \
    pgbackrest \
    curl \
    jq \
    procps \
    ca-certificates \
    && rm -rf /var/lib/apt/lists/*

# Create pgBackRest directories and permissions
RUN mkdir -p -m 770 /var/log/pgbackrest /var/lib/pgbackrest /tmp/pgbackrest /var/spool/pgbackrest \
    && chown -R postgres:postgres /var/log/pgbackrest /var/lib/pgbackrest /tmp/pgbackrest /var/spool/pgbackrest

# Copy configuration files
COPY primary/postgresql.conf /etc/postgresql/primary.conf
COPY replica/postgresql.conf /etc/postgresql/replica.conf

EXPOSE 5432
