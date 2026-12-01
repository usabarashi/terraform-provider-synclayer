resource "synclayer_sxep200w" "gateway" {
  lan_dhcp_active   = true
  lan_dhcp_start_ip = "192.168.0.100"
  lan_dhcp_end_ip   = "192.168.0.149"

  wifi_radio {
    band      = "2.4g"
    channel   = "auto"
    bandwidth = "20"
  }

  wifi_ssid {
    band     = "2.4g"
    index    = 0
    name     = "home"
    password = var.wifi_password
  }

  port_forwarding {
    service_type        = "SSH"
    ip_address          = "192.168.0.10"
    protocol            = "tcp"
    local_port_start    = 22
    local_port_end      = 22
    external_port_start = 2222
    external_port_end   = 2222
  }

  reserved_ip {
    mac_address = "AA:BB:CC:DD:EE:FF"
    ip_address  = "192.168.0.20"
    device_name = "nas"
  }
}

variable "wifi_password" {
  type      = string
  sensitive = true
}
