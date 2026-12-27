package protocol

import "testing"

func TestParseArg(t *testing.T) {
	tests := []struct {
		uri     string
		want    Target
		wantErr bool
	}{
		{uri: "hush://proj", want: Target{Project: "proj"}},
		{uri: "hush://proj/prod", want: Target{Project: "proj", Env: "prod"}},
		{uri: "hush://proj/prod/DB_URL", want: Target{Project: "proj", Env: "prod", Key: "DB_URL"}},
		{uri: "hush://proj/@env/DB_URL", want: Target{Project: "proj", Env: "@env", Key: "DB_URL"}},
		{uri: "hush://proj/prod/DB_URL?x=1#frag", want: Target{Project: "proj", Env: "prod", Key: "DB_URL"}},
		{uri: "hush://DeMo/Prod/DB_URL", want: Target{Project: "demo", Env: "Prod", Key: "DB_URL"}},
		{uri: "http://proj/prod/DB_URL", wantErr: true},
		{uri: "hush://", wantErr: true},
		{uri: "hush://a/b/c/d", wantErr: true},
		{uri: "hush://../prod/KEY", wantErr: true},
		{uri: "hush://proj/./KEY", wantErr: true},
		{uri: "hush://@env/prod/KEY", wantErr: true},
		{uri: "hush://proj/prod/@env", wantErr: true},
	}
	for _, tc := range tests {
		got, err := ParseArg(tc.uri)
		if tc.wantErr {
			if err == nil {
				t.Errorf("ParseArg(%q) expected error, got %+v", tc.uri, got)
			}
			continue
		}
		if err != nil {
			t.Errorf("ParseArg(%q) unexpected error: %v", tc.uri, err)
			continue
		}
		if got != tc.want {
			t.Errorf("ParseArg(%q) = %+v, want %+v", tc.uri, got, tc.want)
		}
	}
}
