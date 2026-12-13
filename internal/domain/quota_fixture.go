package domain

// Fixture shaped exactly like agent-profile usage --format json output
// (UsageReport array; remaining_percent authoritative; resets_at RFC3339).
const UsageFixture = `[
 {"tool":"codex","profile":"work","account":"kam@example.com","plan":"pro","status":"Active",
  "primary_window":{"label":"5h","remaining_percent":58,"used_percent":42,"window":18000000000000,"resets_at":"2026-12-13T15:00:00+09:00"},
  "secondary_window":{"label":"weekly","remaining_percent":0,"used_percent":100,"resets_at":"2026-12-20T00:00:00+09:00"},
  "credits":{"has_credits":true,"unlimited":false,"balance":"12.50"},
  "updated_at":"2026-12-13T09:00:00+09:00"},
 {"tool":"agy","profile":"personal","status":"Active",
  "groups":[{"name":"Gemini Models","primary_window":{"label":"5h","remaining_percent":80,"used_percent":20}}]},
 {"tool":"cursor","profile":"default","status":"Not logged in"}
]`
