// Package drivers registers pure-Go database/sql drivers for PostgreSQL
// ("postgres"), MySQL/MariaDB ("mysql"), and SQLite ("sqlite") so Mode B
// callers and the kenya-fhir CLI can connect directly via sources/sql.Open.
//
// Mode A transformation callers never need to import this package.
package drivers

import (
	_ "github.com/go-sql-driver/mysql"
	_ "github.com/lib/pq"
	_ "modernc.org/sqlite"
)
