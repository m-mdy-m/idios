# Plans, reminders, and scheduled jobs

## Daily Plans

A Daily Plan belongs to a local calendar date. It has a title, an optional description, and an ordered checklist. You can leave it personal or link it to an IDIOS Issue or Repository.

To create one:

1. Open **Daily Plans**.
2. Select a date.
3. Choose **New Plan**.
4. Enter a title and at least one non-empty checklist task.
5. Optionally link an Issue or Repository.
6. Save the plan and check tasks off as you complete them.

Task completion and timestamps are stored in the workspace database.

## Reminders and notifications

Open **Settings → Notifications** to configure Daily Plan reminders and other notification preferences. Reminders are processed by the local service. The service must be running at the configured time for a reminder to be delivered.

Browser sound requires the Web page to be open and the browser to allow audio playback. Browser notifications require browser permission. Windows desktop alerts use native Windows toast banners and the system notification sound; allow IDIOS in Windows Settings → System → Notifications. The local service must remain running when a reminder is due.

## Scheduled Jobs

Scheduled Jobs run supported IDIOS actions once or on a recurring schedule. Open **Jobs** to create, pause, resume, edit, run, or remove a job. The local service checks due schedules on startup and every 15 seconds, so reminders that became due while IDIOS was stopped are processed when the service starts again. Eligible reminders are written to the in-app inbox. When global notifications and the individual job's **Notify** option are enabled, the service also attempts an operating-system notification. A failed native notification does not remove the durable inbox entry: IDIOS records the failed OS delivery in a persistent retry queue and tries again on later scheduler ticks, including after a service restart. Inspect IDIOS diagnostics and your OS notification permissions if no banner appears. The local service must remain running; stopping it pauses schedule processing until it starts again.

A schedule is not a promise that an external computer will run while your machine is off. Keep IDIOS running when you need local scheduled work to execute.

## Activity

Plan progress and supported job/notification events can appear in Activity. Use Activity to review what happened and when.
