package redact_test

import "testing"

// dbURL joins the parts of a URL with a password. The URL is built at run time,
// never written as one literal, so the secret scanner stays quiet (research R9).
func dbURL(scheme, user, password, rest string) string {
	return scheme + "://" + user + ":" + password + "@" + rest
}

func init() {
	// Short, low entropy passwords: later rules (env_secret, high_entropy) must not
	// change the expected output.
	pw := lowEntropy(10)
	mask := marker("password")
	one := map[string]int{"db_url": 1}

	// urlCase builds one positive case: the password becomes the password marker,
	// everything else stays (FR-006).
	urlCase := func(scheme, user, password, rest string) posCase {
		return posCase{
			in:    "dsn " + dbURL(scheme, user, password, rest) + " end",
			want:  "dsn " + dbURL(scheme, user, mask, rest) + " end",
			types: one,
		}
	}

	register("db_url", typeCases{
		pos: []posCase{
			urlCase("postgres", "app", pw, "db.example.com:5432/shop?sslmode=disable"),
			urlCase("mysql", "root", pw, "10.0.0.5:3306/shop?charset=utf8"),
			urlCase("redis", "default", pw, "cache.example.com:6379/0"),
			urlCase("amqp", "guest", pw, "mq.example.com:5672/vhost?heartbeat=30"),
			// A raw @ in the password: the full password is masked (research R7).
			urlCase("postgres", "app", "p"+"@"+"ss", "db.example.com:5432/shop"),
			// A URL at the start of the text and inside quotes.
			{
				in:    dbURL("postgres", "app", pw, "localhost/shop"),
				want:  dbURL("postgres", "app", mask, "localhost/shop"),
				types: one,
			},
			{
				in:    `"` + dbURL("mysql", "root", pw, "localhost:3306/shop") + `"`,
				want:  `"` + dbURL("mysql", "root", mask, "localhost:3306/shop") + `"`,
				types: one,
			},
		},
		neg: []string{
			"https://user@host",
			"https://host/path",
			"user:@host",
			"postgres://app:@db.example.com/shop",
			// An already masked password is protected by the marker rule.
			dbURL("postgres", "app", mask, "db.example.com:5432/shop"),
		},
	})
}

// TestDBURL runs the table cases of the db_url type.
func TestDBURL(t *testing.T) {
	runTypeCases(t, "db_url")
}
