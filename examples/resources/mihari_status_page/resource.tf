# The slug is the address of the page (https://<slug>.status.mihari.io) and is
# unique across all Mihari organizations. It cannot be changed in place:
# changing it destroys and recreates the page, with its subscribers,
# maintenance windows, translations and custom domain. Protect production
# pages with `lifecycle { prevent_destroy = true }`.
resource "mihari_status_page" "public" {
  name           = "Acme status"
  slug           = "acme"
  headline       = "Live status of the Acme platform"
  website_url    = "https://acme.example.com"
  brand_color    = "#4f46e5"
  theme          = "dark"
  history_window = 30

  # Remove the block to remove the banner.
  announcement = {
    enabled = true
    text    = "Scheduled database maintenance on Sunday from 02:00 to 03:00 UTC."
    level   = "warning"
  }
}

# An internal page restricted by password and IP allow-list. Both are
# Platform add-ons billed per page per month (HTTP 403 on the Free plan).
variable "internal_status_password" {
  type      = string
  sensitive = true
  ephemeral = true # never written to the plan or the state
}

resource "mihari_status_page" "internal" {
  name    = "Acme internal status"
  slug    = "acme-internal"
  noindex = true

  # Write-only (Terraform >= 1.11): sent on create and whenever the version
  # changes. Bump the version to rotate the password; remove both attributes
  # to remove the protection.
  password_wo         = var.internal_status_password
  password_wo_version = 1

  # IPv4 addresses or CIDR blocks; IPv6 visitors are matched by exact address
  # only, so list IPv6 addresses, not blocks.
  allowed_ips = ["203.0.113.0/24", "2001:db8::1"]
}

output "public_status_page_url" {
  value = mihari_status_page.public.public_url
}
