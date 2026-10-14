resource "mihari_status_page" "public" {
  name = "Acme status"
  slug = "acme"
}

# Sections are shown by ascending position. Set positions to control the
# order from Terraform, or leave them unset to append each new section and
# let the web editor reorder them without drift.
resource "mihari_status_page_section" "core" {
  status_page_id = mihari_status_page.public.id
  title          = "Core services"
  position       = 0
}

resource "mihari_status_page_section" "integrations" {
  status_page_id = mihari_status_page.public.id
  title          = "Integrations"
  collapsible    = false
  position       = 1
}
