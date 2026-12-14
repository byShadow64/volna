package dnsroute

// Provider is the public desktop description. Only IDs travel back from
// the UI. Neither custom URLs nor bootstrap addresses are accepted over IPC.
type Provider struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Kind   string `json:"kind"`
	Manual bool   `json:"manual"`
}

// The stable order breaks measurement ties. A nonempty kind always requires
// manual selection, including services which can redirect selected sites.
// For operator documentation and validation policy see docs/DNS.md.
var directory = []struct{ id, name, kind, endpoint string }{
	{"google", "Google", "", "https://dns.google/dns-query"},
	{"cloudflare", "Cloudflare", "", "https://cloudflare-dns.com/dns-query"},
	{"quad9", "Quad9", "", "https://dns.quad9.net/dns-query"},
	{"adguard", "AdGuard", "", "https://unfiltered.adguard-dns.com/dns-query"},
	{"mullvad", "Mullvad", "", "https://dns.mullvad.net/dns-query"},
	{"controld", "Control D", "", "https://freedns.controld.com/p0"},
	{"digiges", "DigiGes", "", "https://dns.digitale-gesellschaft.ch/dns-query"},
	{"libredns", "LibreDNS", "", "https://doh.libredns.gr/dns-query"},
	{"uncensored", "UncensoredDNS", "", "https://anycast.uncensoreddns.org/dns-query"},
	{"dns4eu", "DNS4EU", "", "https://unfiltered.joindns4.eu/dns-query"},
	{"cznic", "CZ.NIC", "", "https://odvr.nic.cz/dns-query"},
	{"dnssb", "DNS.SB", "", "https://doh.sb/dns-query"},
	{"gcore", "Gcore", "", "https://gcoredns.com/dns-query"},
	{"ffmuc", "Freifunk München", "", "https://doh.ffmuc.net/dns-query"},
	{"stormy", "StormyCloud", "manual", "https://dns.stormycloud.org/dns-query"},
	{"cira", "CIRA Private", "manual", "https://private.canadianshield.cira.ca/dns-query"},
	{"wikimedia", "Wikimedia", "manual", "https://wikimedia-dns.org/dns-query"},
	{"yandex", "Yandex DNS", "manual", "https://common.dot.dns.yandex.net/dns-query"},
	{"opendns", "OpenDNS", "filter", "https://doh.opendns.com/dns-query"},
	{"dns4eu-protect", "DNS4EU Protective", "filter", "https://protective.joindns4.eu/dns-query"},
	{"dnsforge", "dnsforge.de", "filter", "https://dnsforge.de/dns-query"},
	{"adguard-filter", "AdGuard Default", "filter", "https://dns.adguard-dns.com/dns-query"},
	{"adguard-family", "AdGuard Family", "filter", "https://family.adguard-dns.com/dns-query"},
	{"yandex-safe", "Yandex Safe", "filter", "https://safe.dot.dns.yandex.net/dns-query"},
	{"yandex-family", "Yandex Family", "filter", "https://family.dot.dns.yandex.net/dns-query"},
	{"cleanbrowsing", "CleanBrowsing Security", "filter", "https://doh.cleanbrowsing.org/doh/security-filter/"},
	{"controld-ads", "Control D Ads", "filter", "https://freedns.controld.com/p2"},
	{"geohide", "GeoHide", "smart", "https://geohide.ru/dns-query"},
	{"geohide-eu", "GeoHide EU", "smart", "https://eu.geohide.ru/dns-query"},
	{"geohide-us", "GeoHide US", "smart", "https://us.geohide.ru/dns-query"},
	{"malw", "Malw.link", "smart", "https://dns.malw.link/dns-query"},
	{"comss", "Comss.one", "smart", "https://dns.comss.one/dns-query"},
	{"dnsai", "DNS-AI", "smart", "https://dns.dns-ai.ru/dns-query"},
	{"bezmezhau", "Bezmezhau", "smart", "https://dns.bezmezhau.com/dns-query"},
	{"dnsdoh", "dnsdoh.art", "smart", "https://dnsdoh.art/dns-query"},
	{"astracat", "AstraCat", "smart", "https://dns.astracat.network/dns-query"},
}

var providers = func() map[string]string {
	out := make(map[string]string, len(directory))
	for _, d := range directory {
		out[d.id] = d.endpoint
	}
	return out
}()

// Directory returns a copy, independent of the immutable transport catalog.
func Directory() []Provider {
	all := make([]Provider, len(directory))
	for i, d := range directory {
		all[i] = Provider{d.id, d.name, d.kind, d.kind != ""}
	}
	return all
}

func Providers() []string {
	ids := make([]string, len(directory))
	for i, d := range directory {
		ids[i] = d.id
	}
	return ids
}

func AutomaticProviders() []string {
	ids := make([]string, 0, len(directory))
	for _, d := range directory {
		if d.kind == "" {
			ids = append(ids, d.id)
		}
	}
	return ids
}

func Automatic(id string) bool {
	for _, d := range directory {
		if d.id == id {
			return d.kind == ""
		}
	}
	return false
}
