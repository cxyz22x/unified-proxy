package com.unifiedproxy.vpn.ui

import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.activity.viewModels
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.lifecycle.viewmodel.CompositionLocalProvider
import com.unifiedproxy.vpn.data.SettingsViewModel
import com.unifiedproxy.vpn.di.hiltViewModel
import com.unifiedproxy.vpn.ui.theme.Theme.UnifiedProxyVpn
import dagger.hilt.android.AndroidEntryPoint
import javax.inject.Inject

@AndroidEntryPoint
class MainActivity : ComponentActivity() {
    @Inject
    lateinit var viewModelFactory: SettingsViewModel.Factory
    
    private val viewModel: SettingsViewModel by hiltViewModel { viewModelFactory }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        // Force dark theme
        setTheme(R.style.Theme_UnifiedProxyVpn)
        
        setContent {
            UnifiedProxyVpnTheme {
                Surface(
                    modifier = androidx.compose.ui.Modifier.fillMaxSize(),
                    color = MaterialTheme.colorScheme.background
                ) {
                    MainScreen(viewModel = viewModel)
                }
            }
        }
    }
}