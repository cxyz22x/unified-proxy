package com.unifiedproxy.vpn.data

import android.app.Application
import androidx.lifecycle.AndroidViewModel
import androidx.lifecycle.ViewModelProvider
import androidx.lifecycle.viewModelScope
import com.unifiedproxy.vpn.UnifiedNativeBridge
import com.unifiedproxy.vpn.ProxyConfig
import dagger.hilt.android.lifecycle.HiltViewModel
import javax.inject.Inject
import kotlinx.coroutines.launch
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.serialization.decodeFromString
import kotlinx.serialization.json.Json
import kotlinx.serialization.serializer

@HiltViewModel
class SettingsViewModel @Inject constructor(application: Application, private val repository: SettingsRepository) : AndroidViewModel(application) {
    
    // Backend selection
    private val _selectedBackend = MutableStateFlow("vpn")
    val selectedBackend = _selectedBackend.asStateFlow()
    
    // VPN settings
    private val _autoConnect = MutableStateFlow(repository.getAutoConnect())
    val autoConnect = _autoConnect.asStateFlow()
    
    private val _routeMode = MutableStateFlow(repository.getRouteMode())
    val routeMode = _routeMode.asStateFlow()
    
    // Proxy list
    private val _proxyList = MutableStateFlow<List<ProxyConfig>>(emptyList())
    val proxyList = _proxyList.asStateFlow()
    
    private val _selectedProxy = MutableStateFlow<ProxyConfig?>(repository.getSelectedProxy())
    val selectedProxy = _selectedProxy.asStateFlow()
    
    init {
        loadProxies()
    }
    
    fun setSelectedBackend(backend: String) {
        _selectedBackend.value = backend
        repository.saveSelectedBackend(backend)
    }
    
    fun setAutoConnect(enabled: Boolean) {
        _autoConnect.value = enabled
        repository.saveAutoConnect(enabled)
    }
    
    fun setRouteMode(mode: String) {
        _routeMode.value = mode
        repository.saveRouteMode(mode)
    }
    
    fun setSelectedProxy(proxy: ProxyConfig?) {
        _selectedProxy.value = proxy
        if (proxy != null) {
            repository.saveSelectedProxy(proxy)
            // Apply to native VPN
            UnifiedNativeBridge.v2tunConfigureProxy(proxy.toJson())
        }
    }
    
    fun getSelectedProxy(): ProxyConfig? {
        return _selectedProxy.value
    }
    
    fun refreshProxies() {
        viewModelScope.launch {
            val proxies = repository.fetchProxies()
            _proxyList.value = proxies
        }
    }
    
    private fun loadProxies() {
        viewModelScope.launch {
            val proxies = repository.loadProxies()
            _proxyList.value = proxies
        }
    }
    
    class Factory(private val application: Application, private val repository: SettingsRepository) : ViewModelProvider.Factory {
        @Suppress("UNCHECKED_CAST")
        override fun <T : androidx.lifecycle.ViewModel> create(modelClass: Class<T>): T {
            return SettingsViewModel(
                    application = application,
                repository = repository
            ) as T
        }
    }
}

class SettingsRepository(private val context: android.content.Context) {
    companion object {
        private const val PREFS_NAME = "unified_proxy_settings"
        private const val KEY_AUTO_CONNECT = "auto_connect"
        private const val KEY_ROUTE_MODE = "route_mode"
        private const val KEY_SELECTED_BACKEND = "selected_backend"
        private const val KEY_SELECTED_PROXY = "selected_proxy"
        private const val KEY_PROXY_LIST = "proxy_list"
    }
    
    private val prefs = context.getSharedPreferences(PREFS_NAME, android.content.Context.MODE_PRIVATE)
    private val json = kotlinx.serialization.json.Json { ignoreUnknownKeys = true }
    
    fun getAutoConnect(): Boolean = prefs.getBoolean(KEY_AUTO_CONNECT, false)
    
    fun saveAutoConnect(enabled: Boolean) {
        prefs.edit().putBoolean(KEY_AUTO_CONNECT, enabled).apply()
    }
    
    fun getRouteMode(): String = prefs.getString(KEY_ROUTE_MODE, "system") ?: "system"
    
    fun saveRouteMode(mode: String) {
        prefs.edit().putString(KEY_ROUTE_MODE, mode).apply()
    }
    
    fun saveSelectedBackend(backend: String) {
        prefs.edit().putString(KEY_SELECTED_BACKEND, backend).apply()
    }
    
    fun getSelectedProxy(): ProxyConfig? {
        val jsonStr = prefs.getString(KEY_SELECTED_PROXY, null)
        return jsonStr?.let { json.decodeFromString(ProxyConfig.serializer(), it) }
    }
    
    fun saveSelectedProxy(proxy: ProxyConfig) {
        val jsonStr = json.encodeToString(ProxyConfig.serializer(), proxy)
        prefs.edit().putString(KEY_SELECTED_PROXY, jsonStr).apply()
    }
    
    fun loadProxies(): List<ProxyConfig> {
        val jsonStr = prefs.getString(KEY_PROXY_LIST, "[]") ?: "[]"
        return json.decodeFromString(serializer<List<ProxyConfig>>(), jsonStr)
    }
    
    fun saveProxies(proxies: List<ProxyConfig>) {
        val jsonStr = json.encodeToString(serializer<List<ProxyConfig>>(), proxies)
        prefs.edit().putString(KEY_PROXY_LIST, jsonStr).apply()
    }
    
    fun fetchProxies(): List<ProxyConfig> {
        // This would call the native VPN backend to scrape proxies
        // For now return cached
        return loadProxies()
    }
}