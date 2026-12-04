package ru.tinyops.turboist.nativeapp.tasks

import ru.tinyops.turboist.core.model.PlanState
import ru.tinyops.turboist.core.sync.write.TaskEdit
import ru.tinyops.turboist.core.sync.write.TaskWriteRepo
import javax.inject.Inject
import javax.inject.Singleton

/**
 * The list screens' five writes, made against the shared write path.
 *
 * Nothing is decided here: every one of these applies its change to the replica
 * and queues it for the server in a single transaction, and refuses what the
 * server would refuse. This class only names the five the lists use.
 */
@Singleton
class WriteRepoTaskListActions
    @Inject
    constructor(
        private val tasks: TaskWriteRepo,
    ) : TaskListActions {
        override suspend fun complete(
            taskLocalId: Long,
            completedAt: Long?,
        ) {
            tasks.complete(taskLocalId, completedAt)
        }

        override suspend fun uncomplete(taskLocalId: Long) {
            tasks.uncomplete(taskLocalId)
        }

        override suspend fun park(taskLocalId: Long) {
            tasks.plan(taskLocalId, PlanState.BACKLOG)
        }

        override suspend fun planForWeek(taskLocalId: Long) {
            tasks.plan(taskLocalId, PlanState.WEEK)
        }

        override suspend fun duplicateTo(
            taskLocalId: Long,
            dueAt: Long,
            dueHasTime: Boolean,
        ) {
            tasks.duplicate(taskLocalId, dueAt, dueHasTime)
        }

        override suspend fun edit(
            taskLocalId: Long,
            edit: TaskEdit,
        ) {
            tasks.patch(taskLocalId, edit)
        }
    }
