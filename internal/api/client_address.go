package api

import (
	"context"
	"net/http"
	"net/netip"
)

const ipv6NetworkBits = 64

func withClientAddress(clientIPHeader string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		addressContext := context.WithValue(r.Context(), clientAddressKey, readClientAddress(r, clientIPHeader))
		next.ServeHTTP(w, r.WithContext(addressContext))
	})
}

func clientAddress(ctx context.Context) string {
	address, _ := ctx.Value(clientAddressKey).(string)
	return address
}

func readClientAddress(r *http.Request, clientIPHeader string) string {
	if clientIPHeader != "" {
		if ip, valid := singleIPInHeader(r, clientIPHeader); valid {
			return addressForLimits(ip)
		}
	}
	connection, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return addressForLimits(connection.Addr())
}

func singleIPInHeader(r *http.Request, headerName string) (netip.Addr, bool) {
	values := r.Header.Values(headerName)
	if len(values) != 1 {
		return netip.Addr{}, false
	}
	ip, err := netip.ParseAddr(values[0])
	return ip, err == nil
}

func addressForLimits(ip netip.Addr) string {
	ip = ip.Unmap()
	if ip.Is4() {
		return ip.String()
	}
	return netip.PrefixFrom(ip, ipv6NetworkBits).Masked().String()
}
