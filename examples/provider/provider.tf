terraform {
  required_providers {
    mihari = {
      source  = "mihari-inc/mihari"
      version = "~> 2.0"
    }
  }
}

# The API token determines the organization. Prefer the MIHARI_API_TOKEN
# environment variable to keep it out of the configuration.
provider "mihari" {
  # api_url   = "https://platform.mihari.io" # default
  # api_token = var.mihari_api_token         # or MIHARI_API_TOKEN
}
