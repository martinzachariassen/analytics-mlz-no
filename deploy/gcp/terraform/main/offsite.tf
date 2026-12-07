# Off-site copy of the daily backup, in another project and region. Off while
# offsite_backup_project is empty.
#
# The replica and the backups bucket both live in this project and region, so losing the project
# (a compromised account, a mistaken delete) or the region would take both. The backup job only
# gets objectCreator here, and the retention policy keeps every file for
# offsite_backup_retention_days, so neither the job nor anyone else can delete one early (once
# offsite_backup_locked is true, not even a project owner).
#
# Cost: one file a day in Coldline, read only to restore. Coldline bills each file for at least
# 90 days, which the default retention matches.

locals {
  offsite = var.offsite_backup_project != "" ? 1 : 0
}

resource "google_storage_bucket" "offsite" {
  count                       = local.offsite
  project                     = var.offsite_backup_project
  name                        = "${var.project_id}-backups-offsite"
  location                    = var.offsite_backup_location
  storage_class               = "COLDLINE"
  uniform_bucket_level_access = true
  public_access_prevention    = "enforced"
  labels                      = local.labels

  retention_policy {
    retention_period = tostring(var.offsite_backup_retention_days * 86400)
    is_locked        = var.offsite_backup_locked
  }

  lifecycle_rule {
    condition {
      age = var.offsite_backup_retention_days
    }
    action {
      type = "Delete"
    }
  }

  lifecycle {
    prevent_destroy = true
  }
}

resource "google_storage_bucket_iam_member" "backup_writes_offsite" {
  count  = local.offsite
  bucket = google_storage_bucket.offsite[0].name
  role   = "roles/storage.objectCreator"
  member = "serviceAccount:${google_service_account.backup.email}"
}
