package main

type proj struct {
	Name string
	Envs []env
}

type env struct {
	Name string
	Keys []key
}

type key struct {
	Name  string
	UpdAt string
}

func loadProjs() []proj {
	return []proj{
		{
			Name: "coderride",
			Envs: []env{
				{
					Name: "dev",
					Keys: []key{
						{Name: "DB_URL", UpdAt: "2h ago"},
						{Name: "API_KEY", UpdAt: "1d ago"},
						{Name: "JWT_SECRET", UpdAt: "5d ago"},
						{Name: "REDIS_URL", UpdAt: "1w ago"},
					},
				},
				{
					Name: "staging",
					Keys: []key{
						{Name: "DB_URL", UpdAt: "3h ago"},
						{Name: "API_KEY", UpdAt: "3h ago"},
						{Name: "JWT_SECRET", UpdAt: "2w ago"},
						{Name: "SMTP_PASS", UpdAt: "1mo ago"},
					},
				},
				{
					Name: "prod",
					Keys: []key{
						{Name: "DB_URL", UpdAt: "4d ago"},
						{Name: "API_KEY", UpdAt: "1w ago"},
						{Name: "JWT_SECRET", UpdAt: "3w ago"},
					},
				},
			},
		},
		{
			Name: "personal",
			Envs: []env{
				{
					Name: "dev",
					Keys: []key{
						{Name: "OPENAI_API_KEY", UpdAt: "6h ago"},
						{Name: "GH_TOKEN", UpdAt: "2w ago"},
					},
				},
				{
					Name: "prod",
					Keys: []key{
						{Name: "CLOUDFLARE_TOKEN", UpdAt: "9d ago"},
						{Name: "BACKUP_PASSPHRASE", UpdAt: "1mo ago"},
					},
				},
			},
		},
		{
			Name: "hush-demo",
			Envs: []env{
				{
					Name: "dev",
					Keys: []key{
						{Name: "APP_SECRET", UpdAt: "15m ago"},
						{Name: "STRIPE_WEBHOOK_SECRET", UpdAt: "2d ago"},
					},
				},
				{
					Name: "staging",
					Keys: []key{
						{Name: "APP_SECRET", UpdAt: "1d ago"},
					},
				},
				{
					Name: "prod",
					Keys: []key{
						{Name: "APP_SECRET", UpdAt: "5d ago"},
						{Name: "STRIPE_WEBHOOK_SECRET", UpdAt: "5d ago"},
						{Name: "DATABASE_URL", UpdAt: "2w ago"},
					},
				},
			},
		},
	}
}

func (p proj) totalKeys() int {
	n := 0
	for _, e := range p.Envs {
		n += len(e.Keys)
	}
	return n
}

var cfg = struct {
	VaultsDir    string
	UnlockMode   string
	KeyfilePath  string
	MasterKeyEnv string
	DefaultEnv   string
	FailClosed   bool
	RequirePass  bool
}{
	VaultsDir:    "~/.local/share/hushvault/vaults",
	UnlockMode:   "auto",
	KeyfilePath:  "~/.config/hushvault/master.key",
	MasterKeyEnv: "HUSHVAULT_MASTER_KEY",
	DefaultEnv:   "dev",
	FailClosed:   true,
	RequirePass:  false,
}
