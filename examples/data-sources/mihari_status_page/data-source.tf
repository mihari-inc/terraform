# Look a page up by slug (or by id) — e.g. to attach components to a page
# managed in another Terraform configuration.
data "mihari_status_page" "public" {
  slug = "acme"
}

resource "mihari_status_page_component" "search" {
  status_page_id = data.mihari_status_page.public.id
  name           = "Search"
}

output "status_page_url" {
  value = data.mihari_status_page.public.public_url
}
