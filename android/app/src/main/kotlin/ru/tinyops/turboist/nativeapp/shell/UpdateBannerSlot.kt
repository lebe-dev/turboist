package ru.tinyops.turboist.nativeapp.shell

import androidx.navigation.NavDestination
import androidx.navigation.NavDestination.Companion.hasRoute
import ru.tinyops.turboist.nativeapp.navigation.SettingsAboutRoute

/**
 * Whether the update strip belongs above this destination.
 *
 * The About section already offers the release in full, and a screen that draws
 * its own bar would have the strip in the status bar instead of under one.
 */
internal fun NavDestination?.showsUpdateBanner(screenOwnsChrome: Boolean): Boolean =
    !screenOwnsChrome && this?.hasRoute(SettingsAboutRoute::class) != true
