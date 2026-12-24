package execution

import "testing"

func TestEthrexClientType(t *testing.T) {
	client := &Client{}
	client.parseClientVersion("ethrex/v33.0.0-main-0972f6abe56973b7289955389346fa4cb6d45eec/x86_64-unknown-linux-gnu/rustc-v1.97.1")

	if client.clientType != EthrexClient {
		t.Errorf("parsed client type = %v, want %v", client.clientType, EthrexClient)
	}

	if got := ParseClientType(EthrexClient.String()); got != EthrexClient {
		t.Errorf("ParseClientType(%q) = %v, want %v", EthrexClient.String(), got, EthrexClient)
	}
}
