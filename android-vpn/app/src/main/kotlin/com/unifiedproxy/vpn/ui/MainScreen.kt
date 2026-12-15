package com.unifiedproxy.vpn.ui

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.Button
import androidx.compose.material3.Card
import androidx.compose.material3.Divider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.Text
import androidx.compose.material3.TopAppBar
import androidx.compose.material3.TopAppBarDefaults
import androidx.compose.material3.Switch
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ExposedDropdownMenuBox
import androidx.compose.material3.MenuAnchorType
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.ArrowDropDown
import androidx.compose.material.icons.filled.CheckCircle
import androidx.compose.material.icons.filled.Refresh
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.compose.foundation.layout.wrapContentSize
import androidx.lifecycle.lifecycleScope
import com.unifiedproxy.vpn.R
import com.unifiedproxy.vpn.ProxyConfig
import com.unifiedproxy.vpn.data.SettingsViewModel
import com.unifiedproxy.vpn.V2TunVpnService
import com.unifiedproxy.vpn.VpnManager
import kotlinx.coroutines.launch
import kotlinx.coroutines.delay

@OptIn(ExperimentalMaterial3Api::class)

@Composable
fun MainScreen(viewModel: SettingsViewModel) {
    var selectedTab by remember { mutableStateOf(0) }
    val vpnState by remember { mutableStateOf(VpnState.Disconnected) }
    val proxyList by viewModel.proxyList.collectAsStateWithLifecycle(emptyList())
    val selectedBackend by viewModel.selectedBackend.collectAsStateWithLifecycle("vpn")
    val isAutoConnect by viewModel.autoConnect.collectAsStateWithLifecycle(false)
    
    Column(modifier = Modifier.fillMaxSize()) {
        // Top App Bar
        TopAppBar(
            title = { Text("UnifiedProxy VPN", fontWeight = FontWeight.Bold) },
            colors = TopAppBarDefaults.topAppBarColors(
                containerColor = MaterialTheme.colorScheme.surface,
                titleContentColor = MaterialTheme.colorScheme.onSurface
            )
        )
        
        // Tab Row
        TabRow(selectedTab = selectedTab, onTabClick = { selectedTab = it })
        
        // Content
        androidx.compose.foundation.layout.Box(modifier = Modifier.fillMaxSize()) {
            when (selectedTab) {
                0 -> VpnTab(
                    vpnState = vpnState,
                    onConnectClick = { connectVpn() },
                    onDisconnectClick = { disconnectVpn() },
                    selectedBackend = selectedBackend,
                    onBackendChange = { viewModel.setSelectedBackend(it) },
                    proxyList = proxyList,
                    selectedProxy = viewModel.getSelectedProxy(),
                    onProxySelect = { viewModel.setSelectedProxy(it) }
                )
                1 -> ProxyListTab(
                    proxyList = proxyList,
                    onRefresh = { viewModel.refreshProxies() },
                    onAddProxy = { /* show add proxy dialog */ },
                    onProxySelect = { viewModel.setSelectedProxy(it) },
                    selectedProxy = viewModel.getSelectedProxy()
                )
                2 -> SettingsTab(
                    isAutoConnect = isAutoConnect,
                    onAutoConnectChange = { viewModel.setAutoConnect(it) },
                    routeMode = viewModel.routeMode.collectAsStateWithLifecycle("system").value,
                    onRouteModeChange = { viewModel.setRouteMode(it) }
                )
                3 -> LogsTab()
            }
        }
    }
}

@Composable
fun TabRow(selectedTab: Int, onTabClick: (Int) -> Unit) {
    androidx.compose.foundation.layout.Row(
        modifier = Modifier.fillMaxWidth(),
        horizontalArrangement = Arrangement.SpaceEvenly
    ) {
        TabItem("VPN", 0, selectedTab, onTabClick)
        TabItem("Proxies", 1, selectedTab, onTabClick)
        TabItem("Settings", 2, selectedTab, onTabClick)
        TabItem("Logs", 3, selectedTab, onTabClick)
    }
}

@Composable
fun TabItem(text: String, index: Int, selectedTab: Int, onTabClick: (Int) -> Unit) {
    val isSelected = selectedTab == index
    androidx.compose.material3.Text(
        text = text,
        color = if (isSelected) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.onSurfaceVariant,
        fontWeight = if (isSelected) FontWeight.Bold else FontWeight.Normal,
        fontSize = 14.sp,
        modifier = Modifier
            .fillMaxWidth()
            .padding(16.dp)
            .wrapContentSize(Alignment.Center)
    )
}

@Composable
fun VpnTab(
    vpnState: VpnState,
    onConnectClick: () -> Unit,
    onDisconnectClick: () -> Unit,
    selectedBackend: String,
    onBackendChange: (String) -> Unit,
    proxyList: List<ProxyConfig>,
    selectedProxy: ProxyConfig?,
    onProxySelect: (ProxyConfig?) -> Unit
) {
    androidx.compose.foundation.layout.Column(
        modifier = Modifier.fillMaxSize().padding(16.dp),
        verticalArrangement = Arrangement.spacedBy(16.dp)
    ) {
        // VPN Status Card
        Card(
            modifier = Modifier.fillMaxWidth(),
            colors = androidx.compose.material3.CardDefaults.cardColors(
                containerColor = MaterialTheme.colorScheme.surfaceVariant
            )
        ) {
            androidx.compose.foundation.layout.Column(
                modifier = Modifier.padding(24.dp)
            ) {
                Text(
                    text = when (vpnState) {
                        VpnState.Connected -> "VPN Connected"
                        VpnState.Connecting -> "Connecting..."
                        VpnState.Error -> "Connection Error"
                        else -> "VPN Disconnected"
                    },
                    color = when (vpnState) {
                        VpnState.Connected -> Color(0xFF66BB6A)
                        VpnState.Connecting -> Color(0xFFFFCA28)
                        VpnState.Error -> Color(0xFFEF5350)
                        else -> MaterialTheme.colorScheme.onSurfaceVariant
                    },
                    fontSize = 24.sp,
                    fontWeight = FontWeight.Bold
                )
                Text(
                    text = selectedProxy?.name ?: "No proxy selected",
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    fontSize = 14.sp
                )
            }
        }
        
        // Connection Button
        Button(
            onClick = if (vpnState == VpnState.Connected) onDisconnectClick else onConnectClick,
            modifier = Modifier.fillMaxWidth().height(56.dp),
            enabled = vpnState != VpnState.Connecting,
            colors = androidx.compose.material3.ButtonDefaults.buttonColors(
                containerColor = if (vpnState == VpnState.Connected) 
                    Color(0xFFEF5350) else Color(0xFF66BB6A)
            )
        ) {
            Text(
                text = if (vpnState == VpnState.Connected) "Disconnect" else "Connect",
                fontSize = 16.sp,
                fontWeight = FontWeight.Bold,
                color = Color.White
            )
        }
        
        // Backend Selector
        Card(
            modifier = Modifier.fillMaxWidth(),
            colors = androidx.compose.material3.CardDefaults.cardColors(
                containerColor = MaterialTheme.colorScheme.surfaceVariant
            )
        ) {
            androidx.compose.foundation.layout.Column(modifier = Modifier.padding(16.dp)) {
                Text("Backend", fontWeight = FontWeight.Medium, fontSize = 16.sp)
                androidx.compose.foundation.layout.Row(
                    modifier = Modifier.fillMaxWidth().padding(top = 8.dp),
                    horizontalArrangement = Arrangement.SpaceBetween
                ) {
                    Text(selectedBackend, color = MaterialTheme.colorScheme.onSurfaceVariant)
                    androidx.compose.material3.IconButton(onClick = { /* show backend picker */ }) {
                        Icon(
                            imageVector = androidx.compose.material.icons.Icons.Filled.ArrowDropDown,
                            contentDescription = "Select backend"
                        )
                    }
                }
            }
        }
        
        // Proxy Selector
        Card(
            modifier = Modifier.fillMaxWidth(),
            colors = androidx.compose.material3.CardDefaults.cardColors(
                containerColor = MaterialTheme.colorScheme.surfaceVariant
            )
        ) {
            androidx.compose.foundation.layout.Column(modifier = Modifier.padding(16.dp)) {
                Text("Selected Proxy", fontWeight = FontWeight.Medium, fontSize = 16.sp)
                Text(
                    text = selectedProxy?.name ?: "None (Direct)",
                    color = MaterialTheme.colorScheme.onSurface,
                    fontSize = 14.sp,
                    modifier = Modifier.fillMaxWidth().padding(top = 8.dp)
                )
                androidx.compose.material3.TextButton(onClick = { /* show proxy picker */ }) {
                    Text("Change Proxy")
                }
            }
        }
    }
}

@Composable
fun ProxyListTab(
    proxyList: List<ProxyConfig>,
    onRefresh: () -> Unit,
    onAddProxy: () -> Unit,
    onProxySelect: (ProxyConfig?) -> Unit,
    selectedProxy: ProxyConfig?
) {
    androidx.compose.foundation.layout.Column(
        modifier = Modifier.fillMaxSize().padding(16.dp),
        verticalArrangement = Arrangement.spacedBy(16.dp)
    ) {
        // Header with refresh button
        androidx.compose.foundation.layout.Row(
            modifier = Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.SpaceBetween
        ) {
            Text("Proxy List", fontSize = 20.sp, fontWeight = FontWeight.Bold)
            androidx.compose.material3.IconButton(onClick = onRefresh) {
                Icon(
                    imageVector = androidx.compose.material.icons.Icons.Filled.Refresh,
                    contentDescription = "Refresh proxies"
                )
            }
        }
        
        // Proxy List
        LazyColumn(
            modifier = Modifier.fillMaxSize(),
            verticalArrangement = Arrangement.spacedBy(8.dp)
        ) {
            items(proxyList) { proxy ->
                ProxyItem(
                    proxy = proxy,
                    isSelected = selectedProxy?.id == proxy.id,
                    onClick = { onProxySelect(proxy) }
                )
            }
        }
    }
}

@Composable
fun ProxyItem(
    proxy: ProxyConfig,
    isSelected: Boolean,
    onClick: () -> Unit
) {
    Card(
        modifier = Modifier.fillMaxWidth(),
        colors = androidx.compose.material3.CardDefaults.cardColors(
            containerColor = if (isSelected) MaterialTheme.colorScheme.primaryContainer 
                else MaterialTheme.colorScheme.surfaceVariant
        ),
        onClick = onClick
    ) {
        androidx.compose.foundation.layout.Row(
            modifier = Modifier.padding(16.dp),
            horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically
        ) {
            androidx.compose.foundation.layout.Column {
                Text(
                    text = proxy.name,
                    color = if (isSelected) MaterialTheme.colorScheme.onPrimaryContainer else MaterialTheme.colorScheme.onSurface,
                    fontWeight = FontWeight.Medium
                )
                Text(
                    text = "${proxy.type.toUpperCase()} • ${proxy.host}:${proxy.port} • ${proxy.region ?: "Unknown"}",
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    fontSize = 12.sp
                )
                Text(
                    text = "Latency: ${proxy.latency}ms • Score: ${proxy.score}",
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    fontSize = 10.sp
                )
            }
            if (isSelected) {
                Icon(
                    imageVector = androidx.compose.material.icons.Icons.Filled.CheckCircle,
                    contentDescription = "Selected",
                    tint = MaterialTheme.colorScheme.primary
                )
            }
        }
    }
}

@Composable
fun SettingsTab(
    isAutoConnect: Boolean,
    onAutoConnectChange: (Boolean) -> Unit,
    routeMode: String,
    onRouteModeChange: (String) -> Unit
) {
    androidx.compose.foundation.layout.Column(
        modifier = Modifier.fillMaxSize().padding(16.dp),
        verticalArrangement = Arrangement.spacedBy(24.dp)
    ) {
        Card(
            modifier = Modifier.fillMaxWidth(),
            colors = androidx.compose.material3.CardDefaults.cardColors(
                containerColor = MaterialTheme.colorScheme.surfaceVariant
            )
        ) {
            androidx.compose.foundation.layout.Column(modifier = Modifier.padding(16.dp)) {
                Text("General", fontSize = 18.sp, fontWeight = FontWeight.Bold)
                Divider(color = MaterialTheme.colorScheme.outlineVariant, modifier = Modifier.padding(vertical = 16.dp))
                
                // Auto Connect
                androidx.compose.foundation.layout.Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.SpaceBetween,
                                    verticalAlignment = Alignment.CenterVertically
                ) {
                    Text("Auto-connect on boot")
                    androidx.compose.material3.Switch(
                        checked = isAutoConnect,
                        onCheckedChange = onAutoConnectChange
                    )
                }
                
                // Route Mode
                androidx.compose.foundation.layout.Column(
                    modifier = Modifier.fillMaxWidth().padding(top = 16.dp)
                ) {
                    Text("Route Mode", color = MaterialTheme.colorScheme.onSurfaceVariant)
                    androidx.compose.material3.Text(
                        text = routeMode,
                        color = MaterialTheme.colorScheme.onSurface,
                        fontSize = 16.sp
                    )
                }
            }
        }
        
        // About Card
        Card(
            modifier = Modifier.fillMaxWidth(),
            colors = androidx.compose.material3.CardDefaults.cardColors(
                containerColor = MaterialTheme.colorScheme.surfaceVariant
            )
        ) {
            androidx.compose.foundation.layout.Column(modifier = Modifier.padding(16.dp)) {
                Text("About", fontSize = 18.sp, fontWeight = FontWeight.Bold)
                Divider(color = MaterialTheme.colorScheme.outlineVariant, modifier = Modifier.padding(vertical = 16.dp))
                Text("UnifiedProxy VPN", fontWeight = FontWeight.Medium)
                Text("Version 1.0.0", color = MaterialTheme.colorScheme.onSurfaceVariant, fontSize = 14.sp)
                Text("Built with V2-TUN & Unified Proxy Framework", color = MaterialTheme.colorScheme.onSurfaceVariant, fontSize = 12.sp)
            }
        }
    }
}

@Composable
fun LogsTab() {
    androidx.compose.foundation.layout.Column(
        modifier = Modifier.fillMaxSize().padding(16.dp)
    ) {
        Text("Logs", fontSize = 20.sp, fontWeight = FontWeight.Bold)
        // Log display would go here
        Text("Log output will appear here", color = MaterialTheme.colorScheme.onSurfaceVariant)
    }
}

enum class VpnState {
    Disconnected,
    Connecting,
    Connected,
    Error
}

// Helper functions
private fun connectVpn() {
    // Implementation would start VPN service
}

private fun disconnectVpn() {
    // Implementation would stop VPN service
}