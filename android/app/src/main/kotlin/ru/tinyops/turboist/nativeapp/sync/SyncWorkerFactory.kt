package ru.tinyops.turboist.nativeapp.sync

import android.content.Context
import androidx.work.ListenableWorker
import androidx.work.WorkerFactory
import androidx.work.WorkerParameters
import ru.tinyops.turboist.core.sync.trigger.SyncScheduler
import ru.tinyops.turboist.core.sync.trigger.SyncWorker
import ru.tinyops.turboist.nativeapp.updates.UpdateCheckWorker
import ru.tinyops.turboist.nativeapp.updates.UpdateCoordinator
import javax.inject.Inject
import javax.inject.Provider
import javax.inject.Singleton

/**
 * Builds the app's background workers from the dependency graph.
 *
 * A scheduled job can outlive the process that scheduled it: the system may
 * start a fresh one to run work enqueued hours ago by an app the user has since
 * closed. Whatever a worker needs therefore cannot be handed to it at enqueue
 * time — it has to be built when the worker is, from a graph that is itself
 * freshly built. That is the whole reason this class exists, and why the
 * dependencies are taken as [Provider]s: resolving one at run time, not at
 * factory-construction time, keeps the graph from being touched until a worker
 * actually needs it.
 */
@Singleton
class SyncWorkerFactory
    @Inject
    constructor(
        private val scheduler: Provider<SyncScheduler>,
        private val updates: Provider<UpdateCoordinator>,
    ) : WorkerFactory() {
        override fun createWorker(
            appContext: Context,
            workerClassName: String,
            workerParameters: WorkerParameters,
        ): ListenableWorker? =
            when (workerClassName) {
                SyncWorker::class.java.name -> SyncWorker(appContext, workerParameters, scheduler.get())
                UpdateCheckWorker::class.java.name -> UpdateCheckWorker(appContext, workerParameters, updates.get())
                // Returning null for anything else is how a factory says "not mine",
                // which leaves the default one free to build workers this app does not
                // own — a library's, for instance.
                else -> null
            }
    }
