terraform {
  required_providers {
    norix = {
      source = "D2LE2/norix"
    }
  }
}

# The token comes from NORIX_TOKEN.
provider "norix" {
  endpoint = "https://panel.example.com"
}
