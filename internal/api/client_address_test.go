package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestClientAddressUsedByTheLimits(t *testing.T) {
	const headerName = "X-Real-IP"
	const proxyConnection = "10.0.0.1:4000"
	testCases := []struct {
		name           string
		clientIPHeader string
		remoteAddress  string
		headerValues   []string
		want           string
	}{
		{name: "no setting ignores the header", remoteAddress: "198.51.100.7:4000", headerValues: []string{"203.0.113.5"}, want: "198.51.100.7"},
		{name: "setting uses the header", clientIPHeader: headerName, remoteAddress: proxyConnection, headerValues: []string{"203.0.113.5"}, want: "203.0.113.5"},
		{name: "missing header", clientIPHeader: headerName, remoteAddress: proxyConnection, want: "10.0.0.1"},
		{name: "broken header", clientIPHeader: headerName, remoteAddress: proxyConnection, headerValues: []string{"not-an-address"}, want: "10.0.0.1"},
		{name: "two addresses in one header", clientIPHeader: headerName, remoteAddress: proxyConnection, headerValues: []string{"203.0.113.5, 203.0.113.6"}, want: "10.0.0.1"},
		{name: "header sent twice", clientIPHeader: headerName, remoteAddress: proxyConnection, headerValues: []string{"203.0.113.5", "203.0.113.6"}, want: "10.0.0.1"},
		{name: "IPv4 written as IPv6", clientIPHeader: headerName, remoteAddress: proxyConnection, headerValues: []string{"::ffff:203.0.113.5"}, want: "203.0.113.5"},
		{name: "IPv6 counts as its /64", clientIPHeader: headerName, remoteAddress: proxyConnection, headerValues: []string{"2001:db8:1:2::5"}, want: "2001:db8:1:2::/64"},
		{name: "another address in that /64", clientIPHeader: headerName, remoteAddress: proxyConnection, headerValues: []string{"2001:db8:1:2:aaaa:bbbb:cccc:dddd"}, want: "2001:db8:1:2::/64"},
		{name: "another /64", remoteAddress: "[2001:db8:1:3::5]:4000", want: "2001:db8:1:3::/64"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodGet, paramsPath, nil)
			request.RemoteAddr = testCase.remoteAddress
			for _, value := range testCase.headerValues {
				request.Header.Add(headerName, value)
			}

			var got string
			readAddress := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				got = clientAddress(r.Context())
			})
			withClientAddress(testCase.clientIPHeader, readAddress).ServeHTTP(httptest.NewRecorder(), request)

			if got != testCase.want {
				t.Errorf("client address = %q, want %q", got, testCase.want)
			}
		})
	}
}
