package provider

// expectedTypes is the public surface of v2.0.0 — keep it in sync with the
// docs (templates/index.md.tmpl, templates/guides/upgrade-v2.md, CHANGELOG.md).
var expectedTypes = []string{
	"resource.mihari_monitor",
	"resource.mihari_heartbeat",
	"resource.mihari_escalation_policy",
	"resource.mihari_on_call_schedule",
	"resource.mihari_notification_channel",
	"resource.mihari_status_page",
	"resource.mihari_status_page_section",
	"resource.mihari_status_page_component",
	"resource.mihari_telemetry_source",
	"resource.mihari_error_application",

	"data.mihari_member",
	"data.mihari_members",
	"data.mihari_regions",
	"data.mihari_monitor",
	"data.mihari_monitors",
	"data.mihari_heartbeat",
	"data.mihari_escalation_policy",
	"data.mihari_on_call_schedule",
	"data.mihari_notification_channel",
	"data.mihari_status_page",
	"data.mihari_telemetry_source",
}
