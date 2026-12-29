# Cloud Run writes a request log of its own for every request, with the client's IP address and
# full user agent, and Cloud Logging keeps it for 30 days. The server never stores either
# (docs/privacy.md), so the platform must not keep them for it. Request counts, status codes and
# latencies still reach the dashboard and alerts as Cloud Run metrics, which this does not touch.
resource "google_logging_project_exclusion" "run_requests" {
  name        = "${var.service_name}-run-requests"
  description = "Cloud Run request logs of ${var.service_name} and ${local.demo_service}: they carry IP addresses and user agents."
  filter      = "resource.type=\"cloud_run_revision\" AND log_id(\"run.googleapis.com/requests\") AND resource.labels.service_name=(\"${var.service_name}\" OR \"${local.demo_service}\")"
}
