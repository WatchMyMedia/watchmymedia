package geoiptest

import "time"

// The addresses the sample databases know, and one they don't.
const (
	InTown    = "203.0.113.48"   // a town, in a region, in a country
	InRegion  = "198.51.100.7"   // a region and no town
	InCountry = "192.0.2.10"     // a country and nothing more
	InTown6   = "2001:db8::48"   // another town
	Unknown   = "198.51.100.200" // nothing
)

// What the samples say of them.
const (
	Town         = "Exampleton"
	Region       = "Exampleshire"
	Country      = "Exampland"
	CountryCode  = "XE"
	ProviderName = "Example Broadband"
	Town6        = "Sampleford"
	OtherRegion  = "Sampleshire"
	WithinKm     = 20
	TimeZone     = "Europe/London"
)

// DBIPTown is a town database as DB-IP's are.
func DBIPTown(built time.Time) Database {
	region := City("", OtherRegion, Country, CountryCode)
	delete(region, "city")
	country := City("", "", Country, CountryCode)
	delete(country, "city")
	delete(country, "subdivisions")
	return Database{Type: "DBIP-City-Lite", Built: built, Records: map[string]Record{
		"203.0.113.0/24":  City(Town, Region, Country, CountryCode),
		"198.51.100.0/25": region,
		"192.0.2.0/24":    country,
		"2001:db8::/32":   City(Town6, OtherRegion, Country, CountryCode),
	}}
}

// DBIPProvider is a provider database as DB-IP's are.
func DBIPProvider(built time.Time) Database {
	return Database{Type: "DBIP-ASN-Lite (compat=GeoLite2-ASN)", Built: built, RecordSize: 24, Records: map[string]Record{
		"203.0.113.0/24":  Provider(64500, ProviderName),
		"198.51.100.0/25": Provider(64501, "Sample Fiber"),
		"2001:db8::/32":   Provider(64500, ProviderName),
	}}
}

// GeoLiteTown is a town database as MaxMind's are.
func GeoLiteTown(built time.Time) Database {
	return Database{Type: "GeoLite2-City", Built: built, Records: map[string]Record{
		"203.0.113.0/24": GeoLiteCity(Town, Region, Country, CountryCode, WithinKm, TimeZone),
	}}
}

// GeoLiteProvider is a provider database as MaxMind's are.
func GeoLiteProvider(built time.Time) Database {
	return Database{Type: "GeoLite2-ASN", Built: built, RecordSize: 24, Records: map[string]Record{
		"203.0.113.0/24": Provider(64500, ProviderName),
	}}
}
