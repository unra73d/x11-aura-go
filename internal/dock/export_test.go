package dock

// For the test of the settings page, which cannot be in this package: Settings imports it.
var LoadConfig, LoadPanel, Set = loadConfig, loadPanel, (*Config).set
