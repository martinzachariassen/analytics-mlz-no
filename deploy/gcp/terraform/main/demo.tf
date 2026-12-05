# The public demo at var.demo_domain: the same server with DEMO=1, serving a database baked into
# its image (`--target demo` in deploy/docker/Dockerfile). Every deploy seeds a new file, a year
# back and a year ahead of the build, so the demo stays current between releases without
# anything running. Off while demo_domain is empty.
#
# It shares nothing with production but the project: its own image repository, its own service
# account without any role, no bucket, no secret, no Litestream. There is no real data to leak,
# even if demo mode had a bug.

locals {
  demo_enabled = var.demo_domain != ""
  demo_count   = local.demo_enabled ? 1 : 0
  demo_service = "${var.service_name}-demo"
  demo_url     = local.demo_enabled ? "https://${var.demo_domain}" : ""
  # Same origin as the landing page, which firebase.json's CSP already allows; the demo's own
  # CSP comes from the binary, which adds the tracker's origin.
  tracker_script_url = "${local.public_url}/api/script.js"
}

# One image is enough: the demo has no state to roll back to, and each image holds a ~95 MB
# database, so a longer history would soon leave Artifact Registry's 0.5 GB free tier.
resource "google_artifact_registry_repository" "demo" {
  count         = local.demo_count
  repository_id = "analytics-demo"
  location      = var.region
  format        = "DOCKER"
  description   = "public demo images, each with its seeded database"
  labels        = local.labels

  cleanup_policy_dry_run = false
  cleanup_policies {
    id     = "keep-newest"
    action = "KEEP"
    most_recent_versions {
      keep_count = 1
    }
  }
  # A day's grace, so the image a rollout is still pulling is never the one deleted.
  cleanup_policies {
    id     = "delete-replaced"
    action = "DELETE"
    condition {
      older_than = "86400s"
    }
  }
}

resource "google_service_account" "demo" {
  count        = local.demo_count
  account_id   = "analytics-demo"
  display_name = "analytics public demo (no roles)"
}

resource "google_cloud_run_v2_service" "demo" {
  count               = local.demo_count
  name                = local.demo_service
  location            = var.region
  ingress             = "INGRESS_TRAFFIC_ALL"
  deletion_protection = false # nothing to lose: the next deploy seeds a new file
  labels              = local.labels

  template {
    service_account                  = google_service_account.demo[0].email
    max_instance_request_concurrency = 80
    timeout                          = "30s"

    # The file is read-only, so more instances would be safe; one keeps the cost at zero.
    scaling {
      min_instance_count = 0
      max_instance_count = 1
    }

    containers {
      # Replaced on every deploy (Deploy workflow or `make deploy-demo`); Terraform ignores later image changes.
      image = "us-docker.pkg.dev/cloudrun/container/hello"

      ports {
        container_port = 8080
      }

      resources {
        limits = {
          cpu    = "1"
          memory = "512Mi"
        }
        cpu_idle          = true
        startup_cpu_boost = true
      }

      # DEMO=1 and DATABASE_PATH come from the image.
      env {
        name  = "PUBLIC_URL"
        value = local.demo_url
      }
      # Cloud Run's front end is the only proxy: the domain mapping has no Firebase Hosting hop.
      env {
        name  = "PROXY_HOPS"
        value = "1"
      }
      env {
        name  = "LOG_LEVEL"
        value = var.log_level
      }
      # Counted by production, in its own site (var.demo_tracker_site_id).
      env {
        name  = "TRACKER_SCRIPT_URL"
        value = var.demo_tracker_site_id != "" ? local.tracker_script_url : ""
      }
      env {
        name  = "TRACKER_SITE_ID"
        value = var.demo_tracker_site_id
      }

      startup_probe {
        http_get {
          path = "/healthz"
        }
        initial_delay_seconds = 0
        period_seconds        = 2
        timeout_seconds       = 2
        failure_threshold     = 15
      }
    }
  }

  lifecycle {
    ignore_changes = [
      template[0].containers[0].image,
      client,
      client_version,
    ]
  }
}

resource "google_cloud_run_v2_service_iam_member" "demo_public" {
  count    = local.demo_count
  name     = google_cloud_run_v2_service.demo[0].name
  location = google_cloud_run_v2_service.demo[0].location
  role     = "roles/run.invoker"
  member   = "allUsers"
}

# Served straight from Cloud Run, not through Firebase Hosting: the binary serves the dashboard
# itself, with a CSP that allows the tracker's origin. The domain must first be verified in
# Search Console by the account that runs Terraform (deploy/gcp/README.md, "The public demo").
resource "google_cloud_run_domain_mapping" "demo" {
  count    = local.demo_count
  location = var.region
  name     = var.demo_domain

  metadata {
    namespace = var.project_id
    labels    = local.labels
  }

  spec {
    route_name = google_cloud_run_v2_service.demo[0].name
  }
}

# ---------------------------------------------------------------- deploys (deploy.tf)

resource "google_artifact_registry_repository_iam_member" "deploy_push_demo" {
  count      = local.deploy_enabled && local.demo_enabled ? 1 : 0
  location   = google_artifact_registry_repository.demo[0].location
  repository = google_artifact_registry_repository.demo[0].name
  role       = "roles/artifactregistry.writer"
  member     = "serviceAccount:${google_service_account.deploy[0].email}"
}

resource "google_cloud_run_v2_service_iam_member" "deploy_demo" {
  count    = local.deploy_enabled && local.demo_enabled ? 1 : 0
  name     = google_cloud_run_v2_service.demo[0].name
  location = google_cloud_run_v2_service.demo[0].location
  role     = "roles/run.developer"
  member   = "serviceAccount:${google_service_account.deploy[0].email}"
}

resource "google_service_account_iam_member" "deploy_acts_as_demo" {
  count              = local.deploy_enabled && local.demo_enabled ? 1 : 0
  service_account_id = google_service_account.demo[0].name
  role               = "roles/iam.serviceAccountUser"
  member             = "serviceAccount:${google_service_account.deploy[0].email}"
}
