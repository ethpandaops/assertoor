package consensus

import "testing"

func TestEthlambdaClientType(t *testing.T) {
	client := &Client{}
	client.parseClientVersion("ethlambda/v2.0.1-stable-2762796/x86_64-unknown-linux-gnu/rustc-v1.97.1")

	if client.clientType != EthlambdaClient {
		t.Errorf("parsed client type = %v, want %v", client.clientType, EthlambdaClient)
	}

	if got := ParseClientType(EthlambdaClient.String()); got != EthlambdaClient {
		t.Errorf("ParseClientType(%q) = %v, want %v", EthlambdaClient.String(), got, EthlambdaClient)
	}
}
