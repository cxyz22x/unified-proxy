package com.unifiedproxy.vpn.di

import android.content.Context
import com.unifiedproxy.vpn.data.SettingsRepository
import com.unifiedproxy.vpn.data.SettingsViewModel
import dagger.Module
import dagger.Provides
import dagger.hilt.InstallIn
import dagger.hilt.components.SingletonComponent
import javax.inject.Singleton

@Module
@InstallIn(SingletonComponent::class)
object AppModule {
    
    @Provides
    @Singleton
    fun provideSettingsRepository(@dagger.hilt.android.qualifiers.ApplicationContext context: Context): SettingsRepository {
        return SettingsRepository(context)
    }
    
    @Provides
    @Singleton
        fun provideViewModelFactory(@dagger.hilt.android.qualifiers.ApplicationContext context: Context, repository: SettingsRepository): SettingsViewModel.Factory {
            return SettingsViewModel.Factory(context as android.app.Application, repository)
    }
}