output "resource_id" {
  value = azurerm_kubernetes_cluster.this.id
}

output "name" {
  value = azurerm_kubernetes_cluster.this.name
}

output "kubelet_object_id" {
  value = one(azurerm_kubernetes_cluster.this.kubelet_identity[*].object_id)
}
