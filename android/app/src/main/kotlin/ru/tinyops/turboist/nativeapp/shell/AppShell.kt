package ru.tinyops.turboist.nativeapp.shell

import android.content.Intent
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material.icons.automirrored.outlined.ManageSearch
import androidx.compose.material.icons.filled.Menu
import androidx.compose.material.icons.outlined.Checklist
import androidx.compose.material3.DrawerValue
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LargeTopAppBar
import androidx.compose.material3.LocalTextStyle
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalDrawerSheet
import androidx.compose.material3.ModalNavigationDrawer
import androidx.compose.material3.NavigationBar
import androidx.compose.material3.NavigationBarItem
import androidx.compose.material3.NavigationBarItemDefaults
import androidx.compose.material3.PermanentDrawerSheet
import androidx.compose.material3.PermanentNavigationDrawer
import androidx.compose.material3.Scaffold
import androidx.compose.material3.ScaffoldDefaults
import androidx.compose.material3.Text
import androidx.compose.material3.TopAppBar
import androidx.compose.material3.TopAppBarDefaults
import androidx.compose.material3.rememberDrawerState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.input.nestedscroll.nestedScroll
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.navigation.NavBackStackEntry
import androidx.navigation.NavDestination
import androidx.navigation.NavDestination.Companion.hasRoute
import androidx.navigation.NavGraph.Companion.findStartDestination
import androidx.navigation.NavHostController
import androidx.navigation.compose.currentBackStackEntryAsState
import androidx.navigation.compose.rememberNavController
import androidx.navigation.toRoute
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.launch
import ru.tinyops.turboist.core.sync.write.HarpoonTarget
import ru.tinyops.turboist.nativeapp.R
import ru.tinyops.turboist.nativeapp.harpoon.HarpoonEntry
import ru.tinyops.turboist.nativeapp.navigation.AppNavHost
import ru.tinyops.turboist.nativeapp.navigation.AppScreens
import ru.tinyops.turboist.nativeapp.navigation.DrawerDestination
import ru.tinyops.turboist.nativeapp.navigation.LabelsRoute
import ru.tinyops.turboist.nativeapp.navigation.NextWeekRoute
import ru.tinyops.turboist.nativeapp.navigation.PendingTaskLinks
import ru.tinyops.turboist.nativeapp.navigation.ProjectRoute
import ru.tinyops.turboist.nativeapp.navigation.QuickSwitcherSlot
import ru.tinyops.turboist.nativeapp.navigation.RouteTitles
import ru.tinyops.turboist.nativeapp.navigation.SettingsChildRoutes
import ru.tinyops.turboist.nativeapp.navigation.SettingsRoute
import ru.tinyops.turboist.nativeapp.navigation.TaskLinkRoute
import ru.tinyops.turboist.nativeapp.navigation.TaskRoute
import ru.tinyops.turboist.nativeapp.navigation.TemplatesRoute
import ru.tinyops.turboist.nativeapp.navigation.TodayRoute
import ru.tinyops.turboist.nativeapp.switcher.RecentRef
import ru.tinyops.turboist.nativeapp.switcher.SwitcherKind
import ru.tinyops.turboist.nativeapp.sync.SyncStatus

/**
 * Width at which the drawer stops being a temporary overlay and becomes part of
 * the layout. Below it a permanent drawer would eat most of the screen; above
 * it, hiding the destination list behind a tap wastes space that is there.
 */
private val PermanentDrawerBreakpoint = 840.dp

/**
 * How tall the top bar is while the screen is scrolled to the top. Lower than
 * Material's default for a large bar: the title should lead the screen, not
 * take a fifth of it.
 */
private val ExpandedTopBarHeight = 120.dp

/** Past this share of its travel the bar counts as collapsed. */
private const val HALF = 0.5f

/**
 * The places the navigation bar offers on a phone, in its order. They are the
 * four the day is spent between; everything else stays one swipe away in the
 * drawer.
 */
internal val BottomBarDestinations: List<DrawerDestination> =
    listOf(DrawerDestination.Inbox, DrawerDestination.Today, DrawerDestination.Week, DrawerDestination.Projects)

/** Test tag of the navigation bar, which repeats some of the drawer's entries. */
internal const val BOTTOM_BAR_TAG = "bottom-navigation"

/**
 * The signed-in shell: drawer, top bar, and the app's navigation graph.
 *
 * [newIntents] carries links delivered to an already-running app. The graph
 * consumes the launch intent by itself, but a second link arriving while the
 * activity is alive would otherwise be dropped.
 *
 * [unverifiedSession] is true when the app opened on a stored session it could
 * not check with the server. The screens work either way — they read the local
 * replica — but the user is looking at data that has not been reconciled, and
 * that is said rather than hidden.
 *
 * [syncStatus] is the rest of that story: whether a cycle is running, how the
 * last one ended, and how much of the user's own work has not gone out yet. It
 * is drawn in the top bar rather than inside any screen, because it is true of
 * everything below it and because a screen that had to render it would have to
 * know about the engine.
 *
 * [dailyPlanEnabled] is the user's preference for the daily plan, which decides
 * whether the plan is one of the places the drawer offers at all.
 *
 * [pinned] is the shelf of pinned projects and tasks the drawer lists below
 * its destinations.
 *
 * [pendingTaskLinks] holds a link that arrived when there was nothing to show it
 * — during sign-in, or before this tree existed. Following it here is what makes
 * a link tapped on the sign-in screen land on the task once the user is in.
 *
 * [updateBanner] draws the strip between the bar and the screens. It is handed
 * whether the strip belongs there: a screen that already shows the release in
 * full, or draws its own bar, gets none.
 */
@Composable
fun AppShell(
    counts: DrawerCounts,
    newIntents: Flow<Intent>,
    unverifiedSession: Boolean,
    onSignOut: () -> Unit,
    modifier: Modifier = Modifier,
    syncStatus: SyncStatus = SyncStatus(),
    onRetrySync: () -> Unit = {},
    dailyPlanEnabled: Boolean = false,
    pinned: DrawerPinned = DrawerPinned(),
    pendingTaskLinks: PendingTaskLinks = PendingTaskLinks(),
    navController: NavHostController = rememberNavController(),
    screens: AppScreens = AppScreens(),
    updateBanner: @Composable (Boolean) -> Unit = {},
) {
    LaunchedEffect(navController) {
        newIntents.collect { navController.handleDeepLink(it) }
    }

    // A link that had nowhere to land is followed as soon as there is somewhere.
    // The graph is built by the host below this, so the first entry it reports is
    // also the first moment a link can go anywhere at all. It is followed as a
    // single top entry, because the graph may have read the very same link out of
    // the launch intent a moment ago and one tap must leave one screen.
    LaunchedEffect(navController) {
        navController.currentBackStackEntryFlow.first()
        pendingTaskLinks.pending().collect { serverId ->
            navController.navigate(TaskLinkRoute(serverId)) { launchSingleTop = true }
            pendingTaskLinks.followed()
        }
    }

    val backStackEntry by navController.currentBackStackEntryAsState()
    val currentDestination = backStackEntry?.destination
    val drawerState = rememberDrawerState(DrawerValue.Closed)
    val scope = rememberCoroutineScope()

    // What is on screen right now, when it is something that can be hooked onto
    // the jump pair. A project is named the way this device names a row, which is
    // what the pair remembers; a task is too, but it is not here — the task screen
    // draws its own top bar and is handed the control by the graph, because a
    // screen with a bar of its own cannot also be described by this one.
    val harpoonable: HarpoonEntry? =
        backStackEntry?.let { entry ->
            when {
                entry.destination.hasRoute(ProjectRoute::class) ->
                    HarpoonEntry(HarpoonTarget.PROJECT, entry.toRoute<ProjectRoute>().projectLocalId)

                else -> null
            }
        }

    // Jumping is a navigation like any other: the pair holds the ids this device
    // holds its rows under, so an end of it made offline leads somewhere too.
    val jump: (HarpoonEntry) -> Unit = { entry ->
        when (entry.target) {
            HarpoonTarget.TASK -> navController.navigate(TaskRoute(entry.localId))
            HarpoonTarget.PROJECT -> navController.navigate(ProjectRoute(entry.localId))
        }
    }

    // A screen that owns its chrome gets the shell out of the way: no bar of the
    // shell's above its own, and no capture button in the corner it draws in.
    // Only the task screen does — it is the one destination that is about a
    // single thing rather than a list of them, and it needs a back arrow, a pin
    // and an overflow where the shell would put a menu button and a title.
    val screenOwnsChrome =
        currentDestination?.hasRoute(TaskRoute::class) == true ||
            currentDestination?.hasRoute(TaskLinkRoute::class) == true

    // One entry per top-level destination: re-selecting the current one must not
    // stack a second copy, and returning to a destination should find it as it
    // was left rather than reset to the top.
    //
    // The start destination is the exception: a pop that stops at it files the
    // entries it removes under its id, so restoring it would bring back whatever
    // was stacked on top — the project the user was just in — instead of the day.
    val open: (DrawerDestination) -> Unit = { destination ->
        val start = navController.graph.findStartDestination()
        val isStart = start.hasRoute(destination.route::class)
        // The destination is already in the stack with a detail screen opened over it
        // (a project from the Projects list): restoring the saved state would bring that
        // very screen back, so the tap would do nothing. Return to the list instead.
        val returned = !isStart && navController.popBackStack(destination.route::class, inclusive = false)
        if (!returned) {
            navController.navigate(destination.route) {
                popUpTo(start.id) { saveState = !isStart }
                launchSingleTop = true
                restoreState = !isStart
            }
        }
    }

    // A pinned entry is a shortcut to a detail screen, not a top-level place: it
    // stacks on whatever is open, like a tap on a row would, so back returns to
    // where the drawer was opened. Tapping the entry already on screen is a no-op.
    val openProject: Long? =
        backStackEntry?.takeIf { it.destination.hasRoute(ProjectRoute::class) }?.toRoute<ProjectRoute>()?.projectLocalId
    val openTask: Long? =
        backStackEntry?.takeIf { it.destination.hasRoute(TaskRoute::class) }?.toRoute<TaskRoute>()?.taskLocalId
    val openPinnedProject: (Long) -> Unit = { localId ->
        if (openProject != localId) navController.navigate(ProjectRoute(localId))
    }
    val openPinnedTask: (Long) -> Unit = { localId ->
        if (openTask != localId) navController.navigate(TaskRoute(localId))
    }

    val chrome = remember { ShellChrome() }

    CompositionLocalProvider(LocalShellChrome provides chrome) {
        BoxWithConstraints(modifier = modifier.fillMaxSize()) {
            if (maxWidth >= PermanentDrawerBreakpoint) {
                PermanentNavigationDrawer(
                    drawerContent = {
                        PermanentDrawerSheet {
                            AppDrawerContent(
                                counts = counts,
                                selected = { currentDestination.isOn(it) },
                                onSelect = open,
                                onSignOut = onSignOut,
                                dailyPlanEnabled = dailyPlanEnabled,
                                pinned = pinned,
                                selectedProject = openProject,
                                selectedTask = openTask,
                                onOpenProject = openPinnedProject,
                                onOpenTask = openPinnedTask,
                            )
                        }
                    },
                ) {
                    ShellScaffold(
                        currentDestination = currentDestination,
                        openProject = openProject,
                        screenOwnsChrome = screenOwnsChrome,
                        harpoonable = harpoonable,
                        onJump = jump,
                        onOpenDrawer = null,
                        bottomBar = null,
                        chrome = chrome,
                        unverifiedSession = unverifiedSession,
                        syncStatus = syncStatus,
                        onRetrySync = onRetrySync,
                        navController = navController,
                        screens = screens,
                        updateBanner = updateBanner,
                    )
                }
            } else {
                ModalNavigationDrawer(
                    drawerState = drawerState,
                    drawerContent = {
                        ModalDrawerSheet {
                            AppDrawerContent(
                                counts = counts,
                                selected = { currentDestination.isOn(it) },
                                onSelect = { destination ->
                                    open(destination)
                                    // The screen is already on its way in; letting the
                                    // drawer slide away over it reads as part of the
                                    // screen change, so it is put away at once.
                                    scope.launch { drawerState.snapTo(DrawerValue.Closed) }
                                },
                                onSignOut = onSignOut,
                                dailyPlanEnabled = dailyPlanEnabled,
                                pinned = pinned,
                                selectedProject = openProject,
                                selectedTask = openTask,
                                onOpenProject = { localId ->
                                    openPinnedProject(localId)
                                    scope.launch { drawerState.snapTo(DrawerValue.Closed) }
                                },
                                onOpenTask = { localId ->
                                    openPinnedTask(localId)
                                    scope.launch { drawerState.snapTo(DrawerValue.Closed) }
                                },
                            )
                        }
                    },
                ) {
                    ShellScaffold(
                        currentDestination = currentDestination,
                        openProject = openProject,
                        screenOwnsChrome = screenOwnsChrome,
                        harpoonable = harpoonable,
                        onJump = jump,
                        onOpenDrawer = { scope.launch { drawerState.open() } },
                        bottomBar = {
                            BottomBar(selected = { currentDestination.isOn(it) }, onSelect = open)
                        },
                        chrome = chrome,
                        unverifiedSession = unverifiedSession,
                        syncStatus = syncStatus,
                        onRetrySync = onRetrySync,
                        navController = navController,
                        screens = screens,
                        updateBanner = updateBanner,
                    )
                }
            }
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun ShellScaffold(
    currentDestination: NavDestination?,
    openProject: Long?,
    screenOwnsChrome: Boolean,
    harpoonable: HarpoonEntry?,
    onJump: (HarpoonEntry) -> Unit,
    onOpenDrawer: (() -> Unit)?,
    bottomBar: (@Composable () -> Unit)?,
    chrome: ShellChrome,
    unverifiedSession: Boolean,
    syncStatus: SyncStatus,
    onRetrySync: () -> Unit,
    navController: NavHostController,
    screens: AppScreens,
    updateBanner: @Composable (Boolean) -> Unit,
) {
    // The title shrinks into the bar as a list scrolls under it and comes back
    // at the top, which is what keeps a large title from costing a list its rows.
    val scrollBehavior = TopAppBarDefaults.exitUntilCollapsedScrollBehavior()
    // Which half of its travel the bar is in, as a value that changes twice per
    // scroll rather than on every frame of it: read directly, the fraction would
    // recompose the whole bar on each frame the list moves it.
    val barState = scrollBehavior.state
    val collapsed by remember(barState) { derivedStateOf { barState.collapsedFraction >= HALF } }
    var switcherOpen by rememberSaveable { mutableStateOf(false) }
    val currentEntry by navController.currentBackStackEntryAsState()
    val captureButton = currentDestination.allowsCaptureButton() && !screenOwnsChrome && !chrome.selectionActive
    // The Today screen leads the capture sheet with its projects and carries the focus lock.
    val onTodayScreen = currentDestination?.hasRoute(TodayRoute::class) == true
    val onNextWeekScreen = currentDestination?.hasRoute(NextWeekRoute::class) == true
    Scaffold(
        modifier = Modifier.fillMaxSize().nestedScroll(scrollBehavior.nestedScrollConnection),
        // A screen that draws its own bar insets it from the status bar itself;
        // padding the content for it here as well would leave a blank strip
        // the height of the status bar above that bar.
        contentWindowInsets = if (screenOwnsChrome) WindowInsets(0) else ScaffoldDefaults.contentWindowInsets,
        topBar = {
            if (!screenOwnsChrome) {
                val navigationIcon: @Composable () -> Unit = {
                    if (currentDestination.isUnderSettings()) {
                        // A step down from settings leads back up, never into the
                        // drawer: the drawer is how one moves between places, and
                        // this screen is not one. Settings is the fallback for a
                        // stack with nothing behind it.
                        IconButton(
                            onClick = { if (!navController.popBackStack()) navController.navigate(SettingsRoute) },
                        ) {
                            Icon(
                                imageVector = Icons.AutoMirrored.Filled.ArrowBack,
                                contentDescription = stringResource(R.string.common_back),
                            )
                        }
                    } else if (onOpenDrawer != null) {
                        IconButton(onClick = onOpenDrawer) {
                            Icon(
                                imageVector = Icons.Filled.Menu,
                                contentDescription = stringResource(R.string.native_drawer_open),
                            )
                        }
                    }
                }
                val actions: @Composable RowScope.() -> Unit = {
                    // The sync indicator leads the actions because it is the one
                    // thing here whose width changes on its own, several times a
                    // minute. The row is laid out against its right edge, so a
                    // change at its start grows into the empty space beside the
                    // title and leaves every control after it exactly where it
                    // was. Anywhere else, the spinner and the notice chip would
                    // drag the buttons sideways while the user aimed at one.
                    SyncIndicator(
                        status = syncStatus,
                        sessionUnverified = unverifiedSession,
                        onRetry = onRetrySync,
                    )
                    // Picking several tasks used to hide behind a swipe on a row;
                    // the bar is where it can be found without knowing the gesture.
                    val beginSelection = chrome.beginSelection
                    if (beginSelection != null && !chrome.selectionActive) {
                        IconButton(
                            onClick = beginSelection,
                            modifier = Modifier.testTag(SELECT_TASKS_BUTTON_TAG),
                        ) {
                            Icon(
                                imageVector = Icons.Outlined.Checklist,
                                contentDescription = stringResource(R.string.native_selection_begin),
                            )
                        }
                    }
                    // There are no hotkeys on a phone, so the quick switcher has a
                    // button of its own in every screen's bar.
                    IconButton(
                        onClick = { switcherOpen = true },
                        modifier = Modifier.testTag(QUICK_SWITCHER_BUTTON_TAG),
                    ) {
                        Icon(
                            imageVector = Icons.AutoMirrored.Outlined.ManageSearch,
                            contentDescription = stringResource(R.string.quickSwitcher_title),
                        )
                    }
                    // How current the screen is sits with the screen's own
                    // controls: it is a fact about what is on screen, and
                    // drawing it in the bar means it never pushes the list.
                    screens.harpoon(harpoonable, onJump)
                    // The bug shortcut belongs to the day, not to the capture
                    // button's corner: it is filed far less often than ordinary
                    // work and should not sit in the way of adding a task.
                    TodayBugButton(chrome.todayBug.takeUnless { chrome.selectionActive })
                }
                val colors =
                    TopAppBarDefaults.topAppBarColors(
                        containerColor = MaterialTheme.colorScheme.surface,
                        scrolledContainerColor = MaterialTheme.colorScheme.surfaceContainer,
                    )
                val title = stringResource(titleResFor(currentDestination))
                if (currentDestination.isNamedByItsScreen()) {
                    // The screen heads itself with the name of the thing it shows,
                    // so the bar only says what kind of thing that is, quietly: a
                    // large "Project" over a small project name reads upside down.
                    TopAppBar(
                        title = {
                            Text(
                                text = title,
                                style = MaterialTheme.typography.titleSmall,
                                color = MaterialTheme.colorScheme.onSurfaceVariant,
                                maxLines = 1,
                            )
                        },
                        navigationIcon = navigationIcon,
                        actions = actions,
                        colors = colors,
                    )
                } else {
                    // On Today the focus lock sits right after the title, as on the
                    // web: it belongs to the day it locks.
                    LargeTopAppBar(
                        title = {
                            TitleWithLock(
                                title = title,
                                todayLock = onTodayScreen,
                                weekLock = onNextWeekScreen,
                                collapsed = collapsed,
                                screens = screens,
                            )
                        },
                        navigationIcon = navigationIcon,
                        actions = actions,
                        expandedHeight = ExpandedTopBarHeight,
                        colors = colors,
                        scrollBehavior = scrollBehavior,
                    )
                }
            }
        },
        bottomBar = {
            // A picked selection puts its own toolbar along the bottom edge, and
            // two bars there would be a stack of targets with no clear owner.
            if (bottomBar != null && !screenOwnsChrome && !chrome.selectionActive) bottomBar()
        },
    ) { innerPadding ->
        // The update strip sits between the shell's bar and the screen, and is
        // left out where the screen already offers the release in full or draws
        // its own bar. It stays composed either way, because it also opens the
        // package installer once a download started from any screen is verified.
        Column(modifier = Modifier.fillMaxSize().padding(innerPadding)) {
            updateBanner(currentDestination.showsUpdateBanner(screenOwnsChrome))
            // The capture surface sits over the screens rather than inside any one
            // of them: writing something down is reachable from everywhere, and the
            // sheet it raises has to survive moving between destinations.
            Box(modifier = Modifier.fillMaxSize()) {
                AppNavHost(navController = navController, screens = screens)
                screens.quickAdd(captureButton, openProject, onTodayScreen)
                screens.quickSwitcher(
                    QuickSwitcherSlot(
                        open = switcherOpen,
                        onDismiss = { switcherOpen = false },
                        visiting = visitingRef(currentDestination, currentEntry),
                        openTask = { localId -> navController.navigate(TaskRoute(localId)) },
                        openProject = { localId -> navController.navigate(ProjectRoute(localId)) },
                    ),
                )
            }
        }
    }
}

/**
 * The navigation bar a phone gets under every list.
 *
 * It repeats four of the drawer's entries rather than replacing the drawer: the
 * places the day is spent between are a thumb away, and the rest of the catalog
 * keeps the home it has always had.
 */
@Composable
private fun BottomBar(
    selected: (DrawerDestination) -> Boolean,
    onSelect: (DrawerDestination) -> Unit,
) {
    NavigationBar(
        containerColor = MaterialTheme.colorScheme.surfaceContainerLow,
        modifier = Modifier.testTag(BOTTOM_BAR_TAG),
    ) {
        for (destination in BottomBarDestinations) {
            NavigationBarItem(
                selected = selected(destination),
                onClick = { onSelect(destination) },
                icon = { Icon(destination.icon, contentDescription = null) },
                label = { Text(stringResource(destination.labelRes), maxLines = 1) },
                colors =
                    NavigationBarItemDefaults.colors(
                        indicatorColor = MaterialTheme.colorScheme.primaryContainer,
                        selectedIconColor = MaterialTheme.colorScheme.onPrimaryContainer,
                    ),
            )
        }
    }
}

/** Tag of the quick switcher's button in the top bar. */
const val QUICK_SWITCHER_BUTTON_TAG: String = "quick-switcher-button"

/** Tags the top bar button that starts picking several tasks. */
const val SELECT_TASKS_BUTTON_TAG: String = "select-tasks-button"

/** Tags the top bar button that opens capture already tagged as a bug. */
const val TODAY_BUG_BUTTON_TAG: String = "today-bug-button"

/** The task or project on screen, as the quick switcher remembers it; `null` for anything else. */
private fun visitingRef(
    destination: NavDestination?,
    entry: NavBackStackEntry?,
): RecentRef? =
    when {
        entry == null || destination == null -> null
        destination.hasRoute(TaskRoute::class) -> RecentRef(SwitcherKind.TASK, entry.toRoute<TaskRoute>().taskLocalId)
        destination.hasRoute(ProjectRoute::class) ->
            RecentRef(SwitcherKind.PROJECT, entry.toRoute<ProjectRoute>().projectLocalId)
        else -> null
    }

/**
 * Whether the capture button may be drawn over this destination. A screen with a
 * create button of its own in the bottom corner keeps that corner, and settings
 * is not a place for capturing tasks.
 */
private fun NavDestination?.allowsCaptureButton(): Boolean {
    if (this == null) return true
    val ownsCorner = hasRoute(LabelsRoute::class) || hasRoute(TemplatesRoute::class)
    return !ownsCorner && !hasRoute(SettingsRoute::class) && !isUnderSettings()
}

/** True for a destination reached only through settings. */
private fun NavDestination?.isUnderSettings(): Boolean = this != null && SettingsChildRoutes.any { hasRoute(it) }

/** True for a destination whose screen draws the name of what it shows as its own heading. */
private fun NavDestination?.isNamedByItsScreen(): Boolean = this?.hasRoute(ProjectRoute::class) == true

/** True when the drawer entry points at the destination currently on screen. */
private fun NavDestination?.isOn(destination: DrawerDestination): Boolean =
    this?.hasRoute(destination.route::class) == true

/** Title resource for whatever is on screen; the app name is the last resort. */
private fun titleResFor(destination: NavDestination?): Int =
    RouteTitles.all.entries
        .firstOrNull { (routeClass, _) -> destination?.hasRoute(routeClass) == true }
        ?.value
        ?: R.string.native_app_name

/**
 * A screen title with the focus lock control right after it, when [lock] says so.
 *
 * The large bar composes its title twice, once per row, and only fades between
 * them. The lock is drawn in the row on show alone, so a tap on it, the question
 * it asks and its tooltip each exist once. The rows are told apart by the text
 * style the bar hands each: the expanded row's is the larger.
 */
@Composable
private fun TitleWithLock(
    title: String,
    todayLock: Boolean,
    weekLock: Boolean,
    collapsed: Boolean,
    screens: AppScreens,
) {
    val expandedRow = LocalTextStyle.current.fontSize > MaterialTheme.typography.titleLarge.fontSize
    Row(verticalAlignment = Alignment.CenterVertically) {
        Text(
            text = title,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.weight(1f, fill = false),
        )
        if (todayLock && expandedRow != collapsed) screens.todayLock()
        if (weekLock && expandedRow != collapsed) screens.weekLock()
    }
}
