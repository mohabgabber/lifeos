# Backend file index · LifeOS 2.8.0

2027-01-01 · Mohab Gabber · [Change record](changes-2.8.0.md) · [Feature map](../backend/README.md)

Each row maps an original Go file at the project root to its new package or packages. Shared declarations and integration checks can now live separately from feature code. The final section covers additional files under the backend, including SQL and standalone commands.

<details>
<summary>Feature packages · 264 original files</summary>

| Original file | Current locations |
| --- | --- |
| `academy_journey.go` | [academy/academy_journey.go](../backend/academy/academy_journey.go) · [academy/model/academy_journey.go](../backend/academy/model/academy_journey.go) · [internal/platform/academy_journey.go](../backend/internal/platform/academy_journey.go) |
| `access_guard.go` | [access_guard.go](../backend/access_guard.go) · [identity/model/access_guard.go](../backend/identity/model/access_guard.go) · [internal/platform/access_guard.go](../backend/internal/platform/access_guard.go) |
| `account_settings.go` | [integration/fixtures/account_settings.go](../backend/integration/fixtures/account_settings.go) · [profile/model/account_settings.go](../backend/profile/model/account_settings.go) |
| `accounts.go` | [finance/service/accounts.go](../backend/finance/service/accounts.go) · [system/model/accounts.go](../backend/system/model/accounts.go) |
| `alerts.go` | [activity/alerts.go](../backend/activity/alerts.go) |
| `android_blocks.go` | [updates/android_blocks.go](../backend/updates/android_blocks.go) |
| `app_access.go` | [internal/platform/app_access.go](../backend/internal/platform/app_access.go) · [storage/app_access.go](../backend/storage/app_access.go) |
| `app_files.go` | [internal/platform/app_files.go](../backend/internal/platform/app_files.go) · [storage/app_files.go](../backend/storage/app_files.go) |
| `app_items.go` | [internal/platform/app_items.go](../backend/internal/platform/app_items.go) |
| `atlas.go` | [atlas/atlas.go](../backend/atlas/atlas.go) |
| `auth.go` | [identity/auth.go](../backend/identity/auth.go) · [internal/platform/auth.go](../backend/internal/platform/auth.go) |
| `authenticator.go` | [identity/model/authenticator.go](../backend/identity/model/authenticator.go) · [internal/platform/authenticator.go](../backend/internal/platform/authenticator.go) |
| `backfill.go` | [markets/backfill.go](../backend/markets/backfill.go) · [markets/model/backfill.go](../backend/markets/model/backfill.go) |
| `backfill_provider.go` | [markets/model/backfill_provider.go](../backend/markets/model/backfill_provider.go) |
| `backfill_storage.go` | [markets/model/backfill_storage.go](../backend/markets/model/backfill_storage.go) |
| `brief_editions.go` | [home/model/brief_editions.go](../backend/home/model/brief_editions.go) |
| `brief_editor.go` | [home/model/brief_editor.go](../backend/home/model/brief_editor.go) |
| `browser_profile.go` | [profile/model/browser_profile.go](../backend/profile/model/browser_profile.go) |
| `career_feedback.go` | [worklab/career_feedback.go](../backend/worklab/career_feedback.go) · [worklab/model/career_feedback.go](../backend/worklab/model/career_feedback.go) |
| `careers.go` | [worklab/careers.go](../backend/worklab/careers.go) · [worklab/model/careers.go](../backend/worklab/model/careers.go) |
| `careers_bank.go` | [worklab/careers_bank.go](../backend/worklab/careers_bank.go) · [worklab/model/careers_bank.go](../backend/worklab/model/careers_bank.go) |
| `careers_economy.go` | [worklab/model/careers_economy.go](../backend/worklab/model/careers_economy.go) |
| `careers_incubation.go` | [worklab/model/careers_incubation.go](../backend/worklab/model/careers_incubation.go) |
| `careers_placement.go` | [worklab/careers_placement.go](../backend/worklab/careers_placement.go) · [worklab/model/careers_placement.go](../backend/worklab/model/careers_placement.go) |
| `careers_rotation.go` | [worklab/careers_rotation.go](../backend/worklab/careers_rotation.go) · [worklab/model/careers_rotation.go](../backend/worklab/model/careers_rotation.go) |
| `certificate_storage.go` | [finance/model/certificate_storage.go](../backend/finance/model/certificate_storage.go) |
| `certificates.go` | [finance/model/certificates.go](../backend/finance/model/certificates.go) · [finance/service/certificates.go](../backend/finance/service/certificates.go) |
| `cinema_access.go` | [cinema/cinema_access.go](../backend/cinema/cinema_access.go) · [cinema/model/cinema_access.go](../backend/cinema/model/cinema_access.go) |
| `cinema_analysis.go` | [cinema/cinema_analysis.go](../backend/cinema/cinema_analysis.go) · [cinema/model/cinema_analysis.go](../backend/cinema/model/cinema_analysis.go) |
| `cinema_auto.go` | [cinema/cinema_auto.go](../backend/cinema/cinema_auto.go) · [cinema/model/cinema_auto.go](../backend/cinema/model/cinema_auto.go) |
| `cinema_captions.go` | [cinema/cinema_captions.go](../backend/cinema/cinema_captions.go) · [cinema/model/cinema_captions.go](../backend/cinema/model/cinema_captions.go) |
| `cinema_catalog.go` | [cinema/cinema_catalog.go](../backend/cinema/cinema_catalog.go) · [cinema/model/cinema_catalog.go](../backend/cinema/model/cinema_catalog.go) |
| `cinema_collections.go` | [cinema/cinema_collections.go](../backend/cinema/cinema_collections.go) · [cinema/model/cinema_collections.go](../backend/cinema/model/cinema_collections.go) |
| `cinema_completion.go` | [cinema/cinema_completion.go](../backend/cinema/cinema_completion.go) · [cinema/model/cinema_completion.go](../backend/cinema/model/cinema_completion.go) |
| `cinema_continue.go` | [cinema/cinema_continue.go](../backend/cinema/cinema_continue.go) · [cinema/model/cinema_continue.go](../backend/cinema/model/cinema_continue.go) |
| `cinema_import_status.go` | [cinema/cinema_import_status.go](../backend/cinema/cinema_import_status.go) · [cinema/model/cinema_import_status.go](../backend/cinema/model/cinema_import_status.go) |
| `cinema_layout.go` | [cinema/cinema_layout.go](../backend/cinema/cinema_layout.go) · [cinema/model/cinema_layout.go](../backend/cinema/model/cinema_layout.go) |
| `cinema_live.go` | [cinema/model/cinema_live.go](../backend/cinema/model/cinema_live.go) · [internal/platform/cinema_live.go](../backend/internal/platform/cinema_live.go) |
| `cinema_lookup.go` | [cinema/cinema_lookup.go](../backend/cinema/cinema_lookup.go) · [cinema/model/cinema_lookup.go](../backend/cinema/model/cinema_lookup.go) · [internal/platform/cinema_lookup.go](../backend/internal/platform/cinema_lookup.go) |
| `cinema_private_frames.go` | [cinema/model/cinema_private_frames.go](../backend/cinema/model/cinema_private_frames.go) |
| `cinema_render.go` | [cinema/cinema_render.go](../backend/cinema/cinema_render.go) · [cinema/model/cinema_render.go](../backend/cinema/model/cinema_render.go) |
| `cinema_sources.go` | [cinema/cinema_sources.go](../backend/cinema/cinema_sources.go) · [cinema/model/cinema_sources.go](../backend/cinema/model/cinema_sources.go) |
| `cinema_space_other.go` | [internal/platform/cinema_space_other.go](../backend/internal/platform/cinema_space_other.go) |
| `cinema_stream.go` | [cinema/cinema_stream.go](../backend/cinema/cinema_stream.go) · [cinema/model/cinema_stream.go](../backend/cinema/model/cinema_stream.go) |
| `cinema_transfers.go` | [cinema/cinema_transfers.go](../backend/cinema/cinema_transfers.go) · [cinema/model/cinema_transfers.go](../backend/cinema/model/cinema_transfers.go) |
| `client_timings.go` | [serverinfo/client_timings.go](../backend/serverinfo/client_timings.go) |
| `coach_actions.go` | [home/model/coach_actions.go](../backend/home/model/coach_actions.go) |
| `coach_brief.go` | [home/model/coach_brief.go](../backend/home/model/coach_brief.go) · [home/service/coach_brief.go](../backend/home/service/coach_brief.go) |
| `coach_worker.go` | [home/coach_worker.go](../backend/home/coach_worker.go) |
| `companion_action.go` | [home/model/companion_action.go](../backend/home/model/companion_action.go) · [home/service/companion_action.go](../backend/home/service/companion_action.go) |
| `companion_dashboard.go` | [home/model/companion_dashboard.go](../backend/home/model/companion_dashboard.go) · [home/service/companion_dashboard.go](../backend/home/service/companion_dashboard.go) |
| `connect_relay.go` | [music/model/connect_relay.go](../backend/music/model/connect_relay.go) |
| `content_packs.go` | [updates/content_packs.go](../backend/updates/content_packs.go) |
| `csv.go` | [finance/model/csv.go](../backend/finance/model/csv.go) |
| `daily.go` | [daily/daily.go](../backend/daily/daily.go) · [daily/model/daily.go](../backend/daily/model/daily.go) · [daily/records/daily.go](../backend/daily/records/daily.go) · [daily/sessions/daily.go](../backend/daily/sessions/daily.go) · [profile/service/daily.go](../backend/profile/service/daily.go) |
| `daily_analysis.go` | [daily/model/daily_analysis.go](../backend/daily/model/daily_analysis.go) · [daily/records/daily_analysis.go](../backend/daily/records/daily_analysis.go) |
| `daily_calendar.go` | [daily/model/daily_calendar.go](../backend/daily/model/daily_calendar.go) · [daily/records/daily_calendar.go](../backend/daily/records/daily_calendar.go) |
| `daily_combined.go` | [daily/records/daily_combined.go](../backend/daily/records/daily_combined.go) |
| `daily_conditions.go` | [daily/model/daily_conditions.go](../backend/daily/model/daily_conditions.go) · [daily/records/daily_conditions.go](../backend/daily/records/daily_conditions.go) · [daily/sessions/daily_conditions.go](../backend/daily/sessions/daily_conditions.go) |
| `daily_costs.go` | [daily/model/daily_costs.go](../backend/daily/model/daily_costs.go) · [daily/records/daily_costs.go](../backend/daily/records/daily_costs.go) |
| `daily_device.go` | [daily/daily_device.go](../backend/daily/daily_device.go) · [daily/model/daily_device.go](../backend/daily/model/daily_device.go) · [daily/records/daily_device.go](../backend/daily/records/daily_device.go) · [daily/sessions/daily_device.go](../backend/daily/sessions/daily_device.go) |
| `daily_extension.go` | [daily_extension.go](../backend/daily_extension.go) |
| `daily_focus.go` | [daily/records/daily_focus.go](../backend/daily/records/daily_focus.go) · [daily/sessions/daily_focus.go](../backend/daily/sessions/daily_focus.go) |
| `daily_journey.go` | [daily/model/daily_journey.go](../backend/daily/model/daily_journey.go) · [daily/records/daily_journey.go](../backend/daily/records/daily_journey.go) |
| `daily_limits.go` | [daily/model/daily_limits.go](../backend/daily/model/daily_limits.go) |
| `daily_patterns.go` | [daily/model/daily_patterns.go](../backend/daily/model/daily_patterns.go) · [daily/records/daily_patterns.go](../backend/daily/records/daily_patterns.go) |
| `daily_review.go` | [daily/daily_review.go](../backend/daily/daily_review.go) · [daily/model/daily_review.go](../backend/daily/model/daily_review.go) |
| `daily_routine.go` | [daily/daily_routine.go](../backend/daily/daily_routine.go) · [daily/model/daily_routine.go](../backend/daily/model/daily_routine.go) · [daily/records/daily_routine.go](../backend/daily/records/daily_routine.go) · [daily/sessions/daily_routine.go](../backend/daily/sessions/daily_routine.go) |
| `daily_signals.go` | [daily/records/daily_signals.go](../backend/daily/records/daily_signals.go) · [daily/sessions/daily_signals.go](../backend/daily/sessions/daily_signals.go) |
| `daily_time.go` | [daily/model/daily_time.go](../backend/daily/model/daily_time.go) · [daily/records/daily_time.go](../backend/daily/records/daily_time.go) · [daily/sessions/daily_time.go](../backend/daily/sessions/daily_time.go) |
| `daily_usage.go` | [daily/model/daily_usage.go](../backend/daily/model/daily_usage.go) · [daily/records/daily_usage.go](../backend/daily/records/daily_usage.go) |
| `daily_wellbeing.go` | [daily/model/daily_wellbeing.go](../backend/daily/model/daily_wellbeing.go) · [daily/sessions/daily_wellbeing.go](../backend/daily/sessions/daily_wellbeing.go) |
| `daily_widget.go` | [daily/model/daily_widget.go](../backend/daily/model/daily_widget.go) · [daily/records/daily_widget.go](../backend/daily/records/daily_widget.go) |
| `daily_worker.go` | [daily/records/daily_worker.go](../backend/daily/records/daily_worker.go) · [daily/sessions/daily_worker.go](../backend/daily/sessions/daily_worker.go) |
| `dated_rates.go` | [finance/service/dated_rates.go](../backend/finance/service/dated_rates.go) · [markets/model/dated_rates.go](../backend/markets/model/dated_rates.go) |
| `day_desk.go` | [home/service/day_desk.go](../backend/home/service/day_desk.go) |
| `decisions.go` | [system/model/decisions.go](../backend/system/model/decisions.go) |
| `diary.go` | [integration/fixtures/diary.go](../backend/integration/fixtures/diary.go) · [journal/diary.go](../backend/journal/diary.go) |
| `diary_document.go` | [journal/diary_document.go](../backend/journal/diary_document.go) |
| `diary_media.go` | [journal/diary_media.go](../backend/journal/diary_media.go) |
| `direct_links.go` | [media/model/direct_links.go](../backend/media/model/direct_links.go) |
| `direct_media.go` | [media/direct_media.go](../backend/media/direct_media.go) · [media/model/direct_media.go](../backend/media/model/direct_media.go) |
| `documents.go` | [finance/documents.go](../backend/finance/documents.go) · [finance/model/documents.go](../backend/finance/model/documents.go) · [finance/service/documents.go](../backend/finance/service/documents.go) |
| `equity.go` | [finance/model/equity.go](../backend/finance/model/equity.go) · [finance/service/equity.go](../backend/finance/service/equity.go) |
| `exchange_calendar.go` | [markets/model/exchange_calendar.go](../backend/markets/model/exchange_calendar.go) |
| `experience_checkpoints.go` | [syncdata/model/experience_checkpoints.go](../backend/syncdata/model/experience_checkpoints.go) |
| `finance_outlook.go` | [finance/model/finance_outlook.go](../backend/finance/model/finance_outlook.go) |
| `finance_plans.go` | [finance/model/finance_plans.go](../backend/finance/model/finance_plans.go) · [finance/service/finance_plans.go](../backend/finance/service/finance_plans.go) |
| `finance_scenarios.go` | [finance/model/finance_scenarios.go](../backend/finance/model/finance_scenarios.go) |
| `food_art.go` | [health/model/food_art.go](../backend/health/model/food_art.go) |
| `food_refresh.go` | [health/model/food_refresh.go](../backend/health/model/food_refresh.go) |
| `forecasts.go` | [markets/model/forecasts.go](../backend/markets/model/forecasts.go) |
| `frankfurter_history.go` | [markets/model/frankfurter_history.go](../backend/markets/model/frankfurter_history.go) |
| `gym_session.go` | [health/model/gym_session.go](../backend/health/model/gym_session.go) |
| `handoff.go` | [syncdata/handoff.go](../backend/syncdata/handoff.go) · [syncdata/model/handoff.go](../backend/syncdata/model/handoff.go) |
| `health.go` | [health/health.go](../backend/health/health.go) · [health/model/health.go](../backend/health/model/health.go) · [health/service/health.go](../backend/health/service/health.go) |
| `health_barcode.go` | [health/model/health_barcode.go](../backend/health/model/health_barcode.go) |
| `health_body.go` | [health/model/health_body.go](../backend/health/model/health_body.go) |
| `health_days.go` | [health/model/health_days.go](../backend/health/model/health_days.go) |
| `health_food.go` | [health/model/health_food.go](../backend/health/model/health_food.go) · [health/service/health_food.go](../backend/health/service/health_food.go) |
| `health_kitchen.go` | [health/model/health_kitchen.go](../backend/health/model/health_kitchen.go) · [health/service/health_kitchen.go](../backend/health/service/health_kitchen.go) |
| `health_photos.go` | [health/model/health_photos.go](../backend/health/model/health_photos.go) |
| `health_planner.go` | [health/model/health_planner.go](../backend/health/model/health_planner.go) · [health/service/health_planner.go](../backend/health/service/health_planner.go) |
| `health_products.go` | [health/model/health_products.go](../backend/health/model/health_products.go) |
| `hobbies.go` | [games/hobbies.go](../backend/games/hobbies.go) · [internal/platform/hobbies.go](../backend/internal/platform/hobbies.go) |
| `hobby_arena.go` | [games/hobby_arena.go](../backend/games/hobby_arena.go) |
| `hobby_audio.go` | [games/hobby_audio.go](../backend/games/hobby_audio.go) |
| `hobby_morse.go` | [games/hobby_morse.go](../backend/games/hobby_morse.go) · [internal/platform/hobby_morse.go](../backend/internal/platform/hobby_morse.go) |
| `hobby_sprint.go` | [games/hobby_sprint.go](../backend/games/hobby_sprint.go) |
| `hobby_turns.go` | [games/hobby_turns.go](../backend/games/hobby_turns.go) |
| `holding_prices.go` | [finance/model/holding_prices.go](../backend/finance/model/holding_prices.go) · [finance/service/holding_prices.go](../backend/finance/service/holding_prices.go) |
| `home_brief.go` | [home/model/home_brief.go](../backend/home/model/home_brief.go) · [home/service/home_brief.go](../backend/home/service/home_brief.go) |
| `home_weather.go` | [home/model/home_weather.go](../backend/home/model/home_weather.go) · [home/service/home_weather.go](../backend/home/service/home_weather.go) |
| `household.go` | [household.go](../backend/household.go) · [household/household.go](../backend/household/household.go) |
| `household_apps.go` | [household/household_apps.go](../backend/household/household_apps.go) |
| `inbox.go` | [activity/inbox.go](../backend/activity/inbox.go) |
| `inbox_context.go` | [activity/inbox_context.go](../backend/activity/inbox_context.go) |
| `jobs.go` | [routing/jobs.go](../backend/routing/jobs.go) |
| `journal.go` | [finance/model/journal.go](../backend/finance/model/journal.go) · [finance/service/journal.go](../backend/finance/service/journal.go) · [integration/fixtures/journal.go](../backend/integration/fixtures/journal.go) · [internal/testdb/journal.go](../backend/internal/testdb/journal.go) · [journal.go](../backend/journal.go) |
| `journal_list.go` | [finance/model/journal_list.go](../backend/finance/model/journal_list.go) |
| `learning.go` | [academy/learning.go](../backend/academy/learning.go) · [academy/model/learning.go](../backend/academy/model/learning.go) · [integration/fixtures/learning.go](../backend/integration/fixtures/learning.go) |
| `learning_academy.go` | [academy/learning_academy.go](../backend/academy/learning_academy.go) · [academy/model/learning_academy.go](../backend/academy/model/learning_academy.go) |
| `learning_anki.go` | [academy/learning_anki.go](../backend/academy/learning_anki.go) · [academy/model/learning_anki.go](../backend/academy/model/learning_anki.go) |
| `learning_enhance.go` | [academy/model/learning_enhance.go](../backend/academy/model/learning_enhance.go) |
| `learning_evidence.go` | [academy/model/learning_evidence.go](../backend/academy/model/learning_evidence.go) |
| `learning_import.go` | [academy/learning_import.go](../backend/academy/learning_import.go) · [academy/model/learning_import.go](../backend/academy/model/learning_import.go) |
| `learning_links.go` | [academy/model/learning_links.go](../backend/academy/model/learning_links.go) |
| `learning_merge.go` | [academy/model/learning_merge.go](../backend/academy/model/learning_merge.go) |
| `learning_package.go` | [academy/learning_package.go](../backend/academy/learning_package.go) · [academy/model/learning_package.go](../backend/academy/model/learning_package.go) |
| `learning_performance.go` | [academy/model/learning_performance.go](../backend/academy/model/learning_performance.go) |
| `learning_plan.go` | [academy/learning_plan.go](../backend/academy/learning_plan.go) · [academy/model/learning_plan.go](../backend/academy/model/learning_plan.go) |
| `learning_quiz.go` | [academy/learning_quiz.go](../backend/academy/learning_quiz.go) · [academy/model/learning_quiz.go](../backend/academy/model/learning_quiz.go) |
| `learning_reminders.go` | [academy/model/learning_reminders.go](../backend/academy/model/learning_reminders.go) |
| `learning_retire.go` | [academy/model/learning_retire.go](../backend/academy/model/learning_retire.go) · [learning_retire.go](../backend/learning_retire.go) |
| `learning_review.go` | [academy/learning_review.go](../backend/academy/learning_review.go) · [academy/model/learning_review.go](../backend/academy/model/learning_review.go) |
| `learning_sessions.go` | [academy/learning_sessions.go](../backend/academy/learning_sessions.go) · [academy/model/learning_sessions.go](../backend/academy/model/learning_sessions.go) |
| `learning_tutor.go` | [academy/learning_tutor.go](../backend/academy/learning_tutor.go) · [academy/model/learning_tutor.go](../backend/academy/model/learning_tutor.go) |
| `ledger.go` | [finance/ledger.go](../backend/finance/ledger.go) · [finance/model/ledger.go](../backend/finance/model/ledger.go) · [finance/service/ledger.go](../backend/finance/service/ledger.go) |
| `library_desk.go` | [media/library_desk.go](../backend/media/library_desk.go) · [media/model/library_desk.go](../backend/media/model/library_desk.go) |
| `life_attachment.go` | [daily/model/life_attachment.go](../backend/daily/model/life_attachment.go) |
| `life_history.go` | [daily/life_history.go](../backend/daily/life_history.go) · [daily/model/life_history.go](../backend/daily/model/life_history.go) · [daily/records/life_history.go](../backend/daily/records/life_history.go) |
| `life_measures.go` | [daily/life_measures.go](../backend/daily/life_measures.go) · [daily/model/life_measures.go](../backend/daily/model/life_measures.go) · [daily/records/life_measures.go](../backend/daily/records/life_measures.go) |
| `life_moments.go` | [daily/life_moments.go](../backend/daily/life_moments.go) |
| `life_profile.go` | [daily/life_profile.go](../backend/daily/life_profile.go) · [daily/model/life_profile.go](../backend/daily/model/life_profile.go) · [daily/records/life_profile.go](../backend/daily/records/life_profile.go) |
| `life_progress.go` | [daily/life_progress.go](../backend/daily/life_progress.go) · [daily/model/life_progress.go](../backend/daily/model/life_progress.go) · [daily/records/life_progress.go](../backend/daily/records/life_progress.go) |
| `life_quality.go` | [daily/model/life_quality.go](../backend/daily/model/life_quality.go) · [daily/records/life_quality.go](../backend/daily/records/life_quality.go) |
| `life_time.go` | [daily/records/life_time.go](../backend/daily/records/life_time.go) |
| `life_travel.go` | [daily/model/life_travel.go](../backend/daily/model/life_travel.go) · [daily/records/life_travel.go](../backend/daily/records/life_travel.go) |
| `listing_history.go` | [markets/listing_history.go](../backend/markets/listing_history.go) · [markets/model/listing_history.go](../backend/markets/model/listing_history.go) |
| `listing_history_resolve.go` | [markets/model/listing_history_resolve.go](../backend/markets/model/listing_history_resolve.go) |
| `main.go` | [cmd/lifeos/main.go](../backend/cmd/lifeos/main.go) · [internal/platform/main.go](../backend/internal/platform/main.go) · [main.go](../backend/main.go) |
| `market_bridge.go` | [markets/market_bridge.go](../backend/markets/market_bridge.go) · [markets/model/market_bridge.go](../backend/markets/model/market_bridge.go) |
| `market_chart.go` | [markets/market_chart.go](../backend/markets/market_chart.go) · [markets/model/market_chart.go](../backend/markets/model/market_chart.go) |
| `market_directory.go` | [markets/model/market_directory.go](../backend/markets/model/market_directory.go) |
| `market_history.go` | [markets/model/market_history.go](../backend/markets/model/market_history.go) |
| `market_permissions.go` | [markets/model/market_permissions.go](../backend/markets/model/market_permissions.go) |
| `market_studio.go` | [markets/market_studio.go](../backend/markets/market_studio.go) · [markets/model/market_studio.go](../backend/markets/model/market_studio.go) |
| `markets.go` | [integration/fixtures/markets.go](../backend/integration/fixtures/markets.go) · [markets/markets.go](../backend/markets/markets.go) · [markets/model/markets.go](../backend/markets/model/markets.go) |
| `markets_crypto.go` | [markets/model/markets_crypto.go](../backend/markets/model/markets_crypto.go) |
| `markets_world.go` | [markets/model/markets_world.go](../backend/markets/model/markets_world.go) |
| `media_connect.go` | [integration/fixtures/media_connect.go](../backend/integration/fixtures/media_connect.go) · [music/model/media_connect.go](../backend/music/model/media_connect.go) · [music/service/media_connect.go](../backend/music/service/media_connect.go) |
| `media_network.go` | [media/model/media_network.go](../backend/media/model/media_network.go) |
| `media_rooms.go` | [media/model/media_rooms.go](../backend/media/model/media_rooms.go) |
| `mesh.go` | [shield/mesh.go](../backend/shield/mesh.go) |
| `mind.go` | [daily/mind.go](../backend/daily/mind.go) · [daily/model/mind.go](../backend/daily/model/mind.go) · [daily/sessions/mind.go](../backend/daily/sessions/mind.go) · [internal/platform/mind.go](../backend/internal/platform/mind.go) |
| `mind_timer.go` | [daily/model/mind_timer.go](../backend/daily/model/mind_timer.go) · [daily/sessions/mind_timer.go](../backend/daily/sessions/mind_timer.go) |
| `mind_voice.go` | [daily/model/mind_voice.go](../backend/daily/model/mind_voice.go) |
| `music.go` | [music/model/music.go](../backend/music/model/music.go) · [music/music.go](../backend/music/music.go) · [music/service/music.go](../backend/music/service/music.go) |
| `music_art.go` | [music/model/music_art.go](../backend/music/model/music_art.go) · [music/service/music_art.go](../backend/music/service/music_art.go) |
| `music_auto_episode.go` | [music/model/music_auto_episode.go](../backend/music/model/music_auto_episode.go) · [music/service/music_auto_episode.go](../backend/music/service/music_auto_episode.go) |
| `music_catalog.go` | [music/service/music_catalog.go](../backend/music/service/music_catalog.go) |
| `music_edit.go` | [music/model/music_edit.go](../backend/music/model/music_edit.go) · [music/service/music_edit.go](../backend/music/service/music_edit.go) |
| `music_feeds.go` | [music/model/music_feeds.go](../backend/music/model/music_feeds.go) · [music/service/music_feeds.go](../backend/music/service/music_feeds.go) |
| `music_flow.go` | [music/model/music_flow.go](../backend/music/model/music_flow.go) · [music/service/music_flow.go](../backend/music/service/music_flow.go) |
| `music_listen.go` | [music/model/music_listen.go](../backend/music/model/music_listen.go) · [music/service/music_listen.go](../backend/music/service/music_listen.go) |
| `music_match.go` | [music/model/music_match.go](../backend/music/model/music_match.go) · [music/music_match.go](../backend/music/music_match.go) · [music/service/music_match.go](../backend/music/service/music_match.go) |
| `music_radio.go` | [music/model/music_radio.go](../backend/music/model/music_radio.go) · [music/service/music_radio.go](../backend/music/service/music_radio.go) |
| `music_radio_jobs.go` | [music/model/music_radio_jobs.go](../backend/music/model/music_radio_jobs.go) · [music/service/music_radio_jobs.go](../backend/music/service/music_radio_jobs.go) |
| `music_relay.go` | [music/model/music_relay.go](../backend/music/model/music_relay.go) · [music/service/music_relay.go](../backend/music/service/music_relay.go) |
| `music_render.go` | [music/model/music_render.go](../backend/music/model/music_render.go) · [music/service/music_render.go](../backend/music/service/music_render.go) |
| `music_resume.go` | [music/model/music_resume.go](../backend/music/model/music_resume.go) |
| `music_schedule.go` | [music/model/music_schedule.go](../backend/music/model/music_schedule.go) · [music/service/music_schedule.go](../backend/music/service/music_schedule.go) |
| `music_stream.go` | [music/model/music_stream.go](../backend/music/model/music_stream.go) · [music/service/music_stream.go](../backend/music/service/music_stream.go) |
| `music_tags.go` | [music/model/music_tags.go](../backend/music/model/music_tags.go) |
| `music_wave.go` | [music/model/music_wave.go](../backend/music/model/music_wave.go) |
| `narration.go` | [narration/narration.go](../backend/narration/narration.go) |
| `package_destinations.go` | [packages/package_destinations.go](../backend/packages/package_destinations.go) |
| `package_records.go` | [packages/package_records.go](../backend/packages/package_records.go) |
| `package_types.go` | [packages/package_types.go](../backend/packages/package_types.go) |
| `packages.go` | [integration/fixtures/packages.go](../backend/integration/fixtures/packages.go) · [packages.go](../backend/packages.go) · [packages/packages.go](../backend/packages/packages.go) |
| `passkeys.go` | [identity/model/passkeys.go](../backend/identity/model/passkeys.go) |
| `passkeys_login.go` | [identity/model/passkeys_login.go](../backend/identity/model/passkeys_login.go) |
| `passkeys_origin.go` | [identity/model/passkeys_origin.go](../backend/identity/model/passkeys_origin.go) |
| `password_reset.go` | [identity/model/password_reset.go](../backend/identity/model/password_reset.go) · [identity/password_reset.go](../backend/identity/password_reset.go) |
| `performance.go` | [system/model/performance.go](../backend/system/model/performance.go) |
| `personal_experiments.go` | [daily/model/personal_experiments.go](../backend/daily/model/personal_experiments.go) · [daily/records/personal_experiments.go](../backend/daily/records/personal_experiments.go) |
| `planner.go` | [daily/model/planner.go](../backend/daily/model/planner.go) |
| `portal_address.go` | [updates/portal_address.go](../backend/updates/portal_address.go) |
| `position_prices.go` | [finance/model/position_prices.go](../backend/finance/model/position_prices.go) |
| `preference_snapshots.go` | [profile/model/preference_snapshots.go](../backend/profile/model/preference_snapshots.go) · [profile/service/preference_snapshots.go](../backend/profile/service/preference_snapshots.go) |
| `preferences.go` | [profile/model/preferences.go](../backend/profile/model/preferences.go) · [profile/preferences.go](../backend/profile/preferences.go) · [profile/service/preferences.go](../backend/profile/service/preferences.go) |
| `privacy.go` | [profile/model/privacy.go](../backend/profile/model/privacy.go) · [profile/service/privacy.go](../backend/profile/service/privacy.go) |
| `profile.go` | [integration/fixtures/profile.go](../backend/integration/fixtures/profile.go) · [profile/model/profile.go](../backend/profile/model/profile.go) · [profile/service/profile.go](../backend/profile/service/profile.go) |
| `profile_avatar.go` | [profile/model/profile_avatar.go](../backend/profile/model/profile_avatar.go) |
| `profile_mail.go` | [profile/model/profile_mail.go](../backend/profile/model/profile_mail.go) |
| `project_attachment.go` | [projects/model/project_attachment.go](../backend/projects/model/project_attachment.go) · [projects/project_attachment.go](../backend/projects/project_attachment.go) |
| `project_calendar.go` | [projects/model/project_calendar.go](../backend/projects/model/project_calendar.go) · [projects/project_calendar.go](../backend/projects/project_calendar.go) |
| `project_dashboard.go` | [projects/model/project_dashboard.go](../backend/projects/model/project_dashboard.go) · [projects/project_dashboard.go](../backend/projects/project_dashboard.go) |
| `project_links.go` | [projects/model/project_links.go](../backend/projects/model/project_links.go) · [projects/project_links.go](../backend/projects/project_links.go) |
| `project_package.go` | [projects/model/project_package.go](../backend/projects/model/project_package.go) · [projects/project_package.go](../backend/projects/project_package.go) |
| `project_recovery.go` | [projects/model/project_recovery.go](../backend/projects/model/project_recovery.go) · [projects/project_recovery.go](../backend/projects/project_recovery.go) |
| `project_work_links.go` | [projects/model/project_work_links.go](../backend/projects/model/project_work_links.go) · [projects/project_work_links.go](../backend/projects/project_work_links.go) |
| `projects.go` | [projects/model/projects.go](../backend/projects/model/projects.go) · [projects/projects.go](../backend/projects/projects.go) |
| `quant_lab.go` | [worklab/model/quant_lab.go](../backend/worklab/model/quant_lab.go) · [worklab/quant_lab.go](../backend/worklab/quant_lab.go) |
| `quant_portfolio.go` | [worklab/model/quant_portfolio.go](../backend/worklab/model/quant_portfolio.go) |
| `quant_replay.go` | [worklab/model/quant_replay.go](../backend/worklab/model/quant_replay.go) |
| `receipts.go` | [finance/model/receipts.go](../backend/finance/model/receipts.go) · [finance/service/receipts.go](../backend/finance/service/receipts.go) |
| `receipts_image.go` | [finance/model/receipts_image.go](../backend/finance/model/receipts_image.go) |
| `receipts_ocr.go` | [finance/model/receipts_ocr.go](../backend/finance/model/receipts_ocr.go) |
| `recovery.go` | [internal/platform/recovery.go](../backend/internal/platform/recovery.go) · [syncdata/model/recovery.go](../backend/syncdata/model/recovery.go) · [syncdata/recovery.go](../backend/syncdata/recovery.go) |
| `recovery_compare.go` | [syncdata/model/recovery_compare.go](../backend/syncdata/model/recovery_compare.go) · [syncdata/recovery_compare.go](../backend/syncdata/recovery_compare.go) |
| `release_info.go` | [release_info.go](../backend/release_info.go) · [updates/release_info.go](../backend/updates/release_info.go) |
| `research.go` | [research/research.go](../backend/research/research.go) |
| `research_changes.go` | [research/research_changes.go](../backend/research/research_changes.go) |
| `research_citations.go` | [research/research_citations.go](../backend/research/research_citations.go) |
| `research_concepts.go` | [research/research_concepts.go](../backend/research/research_concepts.go) |
| `research_export.go` | [research/research_export.go](../backend/research/research_export.go) |
| `research_index.go` | [research/research_index.go](../backend/research/research_index.go) |
| `research_package.go` | [research/research_package.go](../backend/research/research_package.go) |
| `research_snippet.go` | [research/research_snippet.go](../backend/research/research_snippet.go) |
| `research_types.go` | [research/research_types.go](../backend/research/research_types.go) |
| `retire_254.go` | [retire_254.go](../backend/retire_254.go) · [system/retire_254.go](../backend/system/retire_254.go) |
| `schedule_calendar.go` | [daily/model/schedule_calendar.go](../backend/daily/model/schedule_calendar.go) |
| `security.go` | [identity/model/security.go](../backend/identity/model/security.go) · [internal/platform/security.go](../backend/internal/platform/security.go) · [security.go](../backend/security.go) |
| `server_status.go` | [internal/platform/server_status.go](../backend/internal/platform/server_status.go) · [server_status.go](../backend/server_status.go) · [serverinfo/server_status.go](../backend/serverinfo/server_status.go) |
| `server_status_linux.go` | [internal/platform/server_status_linux.go](../backend/internal/platform/server_status_linux.go) |
| `server_status_other.go` | [internal/platform/server_status_other.go](../backend/internal/platform/server_status_other.go) |
| `server_status_windows.go` | [internal/platform/server_status_windows.go](../backend/internal/platform/server_status_windows.go) |
| `server_timings.go` | [internal/platform/server_timings.go](../backend/internal/platform/server_timings.go) |
| `settings_center.go` | [internal/platform/settings_center.go](../backend/internal/platform/settings_center.go) · [profile/model/settings_center.go](../backend/profile/model/settings_center.go) · [profile/settings_center.go](../backend/profile/settings_center.go) |
| `settings_sync.go` | [internal/platform/settings_sync.go](../backend/internal/platform/settings_sync.go) · [profile/model/settings_sync.go](../backend/profile/model/settings_sync.go) |
| `shared_content.go` | [system/model/shared_content.go](../backend/system/model/shared_content.go) · [system/shared_content.go](../backend/system/shared_content.go) |
| `shield.go` | [shield/shield.go](../backend/shield/shield.go) |
| `snapshots.go` | [snapshots.go](../backend/snapshots.go) · [syncdata/model/snapshots.go](../backend/syncdata/model/snapshots.go) |
| `source_notice.go` | [source_notice.go](../backend/source_notice.go) |
| `spotlight.go` | [activity/spotlight.go](../backend/activity/spotlight.go) |
| `spotlight_pages.go` | [activity/spotlight_pages.go](../backend/activity/spotlight_pages.go) |
| `stock_cache.go` | [markets/model/stock_cache.go](../backend/markets/model/stock_cache.go) · [markets/stock_cache.go](../backend/markets/stock_cache.go) |
| `stock_feeds.go` | [markets/model/stock_feeds.go](../backend/markets/model/stock_feeds.go) |
| `sync.go` | [finance/service/sync.go](../backend/finance/service/sync.go) · [syncdata/model/sync.go](../backend/syncdata/model/sync.go) |
| `toolbox.go` | [toolbox/model/toolbox.go](../backend/toolbox/model/toolbox.go) · [toolbox/toolbox.go](../backend/toolbox/toolbox.go) |
| `toolbox_tools.go` | [toolbox/model/toolbox_tools.go](../backend/toolbox/model/toolbox_tools.go) |
| `toolbox_worker.go` | [toolbox/model/toolbox_worker.go](../backend/toolbox/model/toolbox_worker.go) |
| `transfer_center.go` | [cinema/transfer_center.go](../backend/cinema/transfer_center.go) · [media/model/transfer_center.go](../backend/media/model/transfer_center.go) · [media/transfer_center.go](../backend/media/transfer_center.go) |
| `valuation.go` | [finance/model/valuation.go](../backend/finance/model/valuation.go) · [finance/service/valuation.go](../backend/finance/service/valuation.go) |
| `weather.go` | [weather/weather.go](../backend/weather/weather.go) |
| `wellbeing.go` | [daily/model/wellbeing.go](../backend/daily/model/wellbeing.go) · [daily/records/wellbeing.go](../backend/daily/records/wellbeing.go) · [daily/wellbeing.go](../backend/daily/wellbeing.go) |
| `wellbeing_hub.go` | [daily/model/wellbeing_hub.go](../backend/daily/model/wellbeing_hub.go) · [daily/records/wellbeing_hub.go](../backend/daily/records/wellbeing_hub.go) · [daily/sessions/wellbeing_hub.go](../backend/daily/sessions/wellbeing_hub.go) |
| `wellbeing_patterns.go` | [daily/model/wellbeing_patterns.go](../backend/daily/model/wellbeing_patterns.go) · [daily/records/wellbeing_patterns.go](../backend/daily/records/wellbeing_patterns.go) |
| `whats_new.go` | [updates/whats_new.go](../backend/updates/whats_new.go) |
| `workspace.go` | [profile/service/workspace.go](../backend/profile/service/workspace.go) · [routing/workspace.go](../backend/routing/workspace.go) |
| `youtube.go` | [media/model/youtube.go](../backend/media/model/youtube.go) |
| `youtube_library.go` | [media/model/youtube_library.go](../backend/media/model/youtube_library.go) · [media/youtube_library.go](../backend/media/youtube_library.go) |
| `youtube_worker.go` | [media/model/youtube_worker.go](../backend/media/model/youtube_worker.go) · [media/youtube_worker.go](../backend/media/youtube_worker.go) |

</details>

<details>
<summary>Tests · 139 original files</summary>

| Original file | Current locations |
| --- | --- |
| `academy_games_test.go` | [academy/academy_games_test.go](../backend/academy/academy_games_test.go) |
| `academy_journey_test.go` | [academy/academy_journey_test.go](../backend/academy/academy_journey_test.go) |
| `access_guard_test.go` | [identity/access_guard_test.go](../backend/identity/access_guard_test.go) · [integration/identity/access_guard_test.go](../backend/integration/identity/access_guard_test.go) |
| `account_settings_test.go` | [integration/profile/account_settings_test.go](../backend/integration/profile/account_settings_test.go) |
| `android_blocks_test.go` | [updates/android_blocks_test.go](../backend/updates/android_blocks_test.go) |
| `atlas_test.go` | [integration/atlas/atlas_test.go](../backend/integration/atlas/atlas_test.go) |
| `backfill_test.go` | [integration/markets/backfill_test.go](../backend/integration/markets/backfill_test.go) |
| `browser_profile_test.go` | [integration/workspace/browser_profile_test.go](../backend/integration/workspace/browser_profile_test.go) |
| `careers_bank_test.go` | [integration/worklab/careers_bank_test.go](../backend/integration/worklab/careers_bank_test.go) |
| `careers_economy_test.go` | [worklab/careers_economy_test.go](../backend/worklab/careers_economy_test.go) |
| `careers_incubation_test.go` | [worklab/careers_incubation_test.go](../backend/worklab/careers_incubation_test.go) |
| `careers_placement_test.go` | [worklab/careers_placement_test.go](../backend/worklab/careers_placement_test.go) |
| `careers_test.go` | [worklab/careers_test.go](../backend/worklab/careers_test.go) |
| `certificate_test.go` | [integration/finance/certificate_test.go](../backend/integration/finance/certificate_test.go) |
| `cinema_auto_test.go` | [cinema/cinema_auto_test.go](../backend/cinema/cinema_auto_test.go) · [integration/cinema/cinema_auto_test.go](../backend/integration/cinema/cinema_auto_test.go) |
| `cinema_completion_test.go` | [cinema/cinema_completion_test.go](../backend/cinema/cinema_completion_test.go) |
| `cinema_cover_test.go` | [integration/cinema/cinema_cover_test.go](../backend/integration/cinema/cinema_cover_test.go) |
| `cinema_layout_test.go` | [cinema/cinema_layout_test.go](../backend/cinema/cinema_layout_test.go) · [integration/cinema/cinema_layout_test.go](../backend/integration/cinema/cinema_layout_test.go) |
| `cinema_live_test.go` | [integration/cinema/cinema_live_test.go](../backend/integration/cinema/cinema_live_test.go) |
| `cinema_lookup_test.go` | [cinema/cinema_lookup_test.go](../backend/cinema/cinema_lookup_test.go) |
| `cinema_private_frames_test.go` | [integration/cinema/cinema_private_frames_test.go](../backend/integration/cinema/cinema_private_frames_test.go) |
| `cinema_test.go` | [cinema/cinema_test.go](../backend/cinema/cinema_test.go) · [integration/cinema/cinema_test.go](../backend/integration/cinema/cinema_test.go) |
| `cinema_transfers_test.go` | [cinema/cinema_transfers_test.go](../backend/cinema/cinema_transfers_test.go) · [integration/cinema/cinema_transfers_test.go](../backend/integration/cinema/cinema_transfers_test.go) |
| `coach_actions_test.go` | [home/coach_actions_test.go](../backend/home/coach_actions_test.go) |
| `companion_action_test.go` | [home/companion_action_test.go](../backend/home/companion_action_test.go) · [integration/home/companion_action_test.go](../backend/integration/home/companion_action_test.go) |
| `connect_relay_test.go` | [integration/workspace/connect_relay_test.go](../backend/integration/workspace/connect_relay_test.go) |
| `content_packs_test.go` | [updates/content_packs_test.go](../backend/updates/content_packs_test.go) |
| `csv_test.go` | [integration/finance/csv_test.go](../backend/integration/finance/csv_test.go) |
| `daily_allowance_test.go` | [daily/daily_allowance_test.go](../backend/daily/daily_allowance_test.go) |
| `daily_browser_test.go` | [daily/daily_browser_test.go](../backend/daily/daily_browser_test.go) · [integration/daily/daily_browser_test.go](../backend/integration/daily/daily_browser_test.go) |
| `daily_combined_test.go` | [daily/daily_combined_test.go](../backend/daily/daily_combined_test.go) |
| `daily_conditions_test.go` | [daily/daily_conditions_test.go](../backend/daily/daily_conditions_test.go) · [integration/daily/daily_conditions_test.go](../backend/integration/daily/daily_conditions_test.go) |
| `daily_controls_test.go` | [daily/daily_controls_test.go](../backend/daily/daily_controls_test.go) · [integration/daily/daily_controls_test.go](../backend/integration/daily/daily_controls_test.go) |
| `daily_costs_test.go` | [integration/daily/daily_costs_test.go](../backend/integration/daily/daily_costs_test.go) |
| `daily_device_test.go` | [daily/daily_device_test.go](../backend/daily/daily_device_test.go) · [integration/daily/daily_device_test.go](../backend/integration/daily/daily_device_test.go) |
| `daily_extension_test.go` | [daily_extension_test.go](../backend/daily_extension_test.go) |
| `daily_focus_test.go` | [daily/daily_focus_test.go](../backend/daily/daily_focus_test.go) · [integration/daily/daily_focus_test.go](../backend/integration/daily/daily_focus_test.go) |
| `daily_patterns_test.go` | [daily/daily_patterns_test.go](../backend/daily/daily_patterns_test.go) |
| `daily_places_test.go` | [daily/daily_places_test.go](../backend/daily/daily_places_test.go) |
| `daily_redesign_test.go` | [daily/daily_redesign_test.go](../backend/daily/daily_redesign_test.go) · [integration/daily/daily_redesign_test.go](../backend/integration/daily/daily_redesign_test.go) |
| `daily_review_test.go` | [integration/daily/daily_review_test.go](../backend/integration/daily/daily_review_test.go) |
| `daily_routine_test.go` | [daily/daily_routine_test.go](../backend/daily/daily_routine_test.go) · [integration/daily/daily_routine_test.go](../backend/integration/daily/daily_routine_test.go) |
| `daily_test.go` | [daily/daily_test.go](../backend/daily/daily_test.go) · [integration/daily/daily_test.go](../backend/integration/daily/daily_test.go) |
| `daily_time26_test.go` | [daily/daily_time26_test.go](../backend/daily/daily_time26_test.go) |
| `daily_usage_test.go` | [daily/daily_usage_test.go](../backend/daily/daily_usage_test.go) |
| `daily_widget_test.go` | [daily/daily_widget_test.go](../backend/daily/daily_widget_test.go) · [integration/daily/daily_widget_test.go](../backend/integration/daily/daily_widget_test.go) |
| `day_desk_test.go` | [integration/home/day_desk_test.go](../backend/integration/home/day_desk_test.go) |
| `diary_document_test.go` | [integration/journal/diary_document_test.go](../backend/integration/journal/diary_document_test.go) · [journal/diary_document_test.go](../backend/journal/diary_document_test.go) |
| `diary_test.go` | [integration/journal/diary_test.go](../backend/integration/journal/diary_test.go) |
| `direct_links_test.go` | [integration/media/direct_links_test.go](../backend/integration/media/direct_links_test.go) · [media/direct_links_test.go](../backend/media/direct_links_test.go) |
| `direct_media_test.go` | [integration/media/direct_media_test.go](../backend/integration/media/direct_media_test.go) · [media/direct_media_test.go](../backend/media/direct_media_test.go) |
| `equity_test.go` | [integration/finance/equity_test.go](../backend/integration/finance/equity_test.go) |
| `experience261_test.go` | [integration/workspace/experience261_test.go](../backend/integration/workspace/experience261_test.go) |
| `experience26_test.go` | [integration/workspace/experience26_test.go](../backend/integration/workspace/experience26_test.go) |
| `experience_checkpoints_test.go` | [integration/workspace/experience_checkpoints_test.go](../backend/integration/workspace/experience_checkpoints_test.go) |
| `experience_review_test.go` | [integration/workspace/experience_review_test.go](../backend/integration/workspace/experience_review_test.go) |
| `extension_bundle_test.go` | [extension_bundle_test.go](../backend/extension_bundle_test.go) |
| `finance_plans_test.go` | [integration/finance/finance_plans_test.go](../backend/integration/finance/finance_plans_test.go) |
| `finance_release_test.go` | [finance/finance_release_test.go](../backend/finance/finance_release_test.go) · [integration/finance/finance_release_test.go](../backend/integration/finance/finance_release_test.go) |
| `finance_scenarios_test.go` | [finance/finance_scenarios_test.go](../backend/finance/finance_scenarios_test.go) |
| `finance_statement_test.go` | [finance/finance_statement_test.go](../backend/finance/finance_statement_test.go) · [integration/finance/finance_statement_test.go](../backend/integration/finance/finance_statement_test.go) |
| `food_refresh_test.go` | [health/food_refresh_test.go](../backend/health/food_refresh_test.go) |
| `goal_merge_test.go` | [integration/workspace/goal_merge_test.go](../backend/integration/workspace/goal_merge_test.go) |
| `gym_session_test.go` | [health/gym_session_test.go](../backend/health/gym_session_test.go) |
| `health_kitchen_test.go` | [health/health_kitchen_test.go](../backend/health/health_kitchen_test.go) |
| `health_photos_test.go` | [health/health_photos_test.go](../backend/health/health_photos_test.go) · [integration/health/health_photos_test.go](../backend/integration/health/health_photos_test.go) |
| `health_test.go` | [health/health_test.go](../backend/health/health_test.go) · [integration/health/health_test.go](../backend/integration/health/health_test.go) |
| `hobbies_test.go` | [games/hobbies_test.go](../backend/games/hobbies_test.go) · [integration/games/hobbies_test.go](../backend/integration/games/hobbies_test.go) |
| `hobby_morse_test.go` | [integration/games/hobby_morse_test.go](../backend/integration/games/hobby_morse_test.go) |
| `hobby_radio_test.go` | [games/hobby_radio_test.go](../backend/games/hobby_radio_test.go) |
| `hobby_sprint_test.go` | [games/hobby_sprint_test.go](../backend/games/hobby_sprint_test.go) · [integration/games/hobby_sprint_test.go](../backend/integration/games/hobby_sprint_test.go) |
| `home_brief_sources_test.go` | [home/home_brief_sources_test.go](../backend/home/home_brief_sources_test.go) · [integration/home/home_brief_sources_test.go](../backend/integration/home/home_brief_sources_test.go) |
| `home_weather_test.go` | [home/home_weather_test.go](../backend/home/home_weather_test.go) · [integration/home/home_weather_test.go](../backend/integration/home/home_weather_test.go) |
| `inbox_context_test.go` | [activity/inbox_context_test.go](../backend/activity/inbox_context_test.go) · [integration/activity/inbox_context_test.go](../backend/integration/activity/inbox_context_test.go) |
| `inbox_test.go` | [integration/activity/inbox_test.go](../backend/integration/activity/inbox_test.go) |
| `indexing_test.go` | [integration/workspace/indexing_test.go](../backend/integration/workspace/indexing_test.go) |
| `journal_test.go` | [finance/journal_test.go](../backend/finance/journal_test.go) · [integration/finance/journal_test.go](../backend/integration/finance/journal_test.go) |
| `learning_261_test.go` | [academy/learning_261_test.go](../backend/academy/learning_261_test.go) |
| `learning_links_test.go` | [academy/learning_links_test.go](../backend/academy/learning_links_test.go) · [integration/academy/learning_links_test.go](../backend/integration/academy/learning_links_test.go) |
| `learning_merge_test.go` | [academy/learning_merge_test.go](../backend/academy/learning_merge_test.go) |
| `learning_plan_test.go` | [academy/learning_plan_test.go](../backend/academy/learning_plan_test.go) · [integration/academy/learning_plan_test.go](../backend/integration/academy/learning_plan_test.go) |
| `learning_practice_test.go` | [academy/learning_practice_test.go](../backend/academy/learning_practice_test.go) |
| `learning_test.go` | [integration/academy/learning_test.go](../backend/integration/academy/learning_test.go) |
| `learning_tutor_test.go` | [academy/learning_tutor_test.go](../backend/academy/learning_tutor_test.go) |
| `library_desk_test.go` | [integration/media/library_desk_test.go](../backend/integration/media/library_desk_test.go) · [media/library_desk_test.go](../backend/media/library_desk_test.go) |
| `life_history_test.go` | [daily/life_history_test.go](../backend/daily/life_history_test.go) |
| `life_measures_test.go` | [daily/life_measures_test.go](../backend/daily/life_measures_test.go) |
| `life_progress_test.go` | [daily/life_progress_test.go](../backend/daily/life_progress_test.go) · [integration/daily/life_progress_test.go](../backend/integration/daily/life_progress_test.go) |
| `listing_history_test.go` | [integration/markets/listing_history_test.go](../backend/integration/markets/listing_history_test.go) |
| `market_studio_test.go` | [markets/market_studio_test.go](../backend/markets/market_studio_test.go) |
| `markets_test.go` | [integration/markets/markets_test.go](../backend/integration/markets/markets_test.go) · [markets/markets_test.go](../backend/markets/markets_test.go) |
| `meal_scan_test.go` | [integration/workspace/meal_scan_test.go](../backend/integration/workspace/meal_scan_test.go) |
| `media_connect_test.go` | [integration/media/media_connect_test.go](../backend/integration/media/media_connect_test.go) · [media/media_connect_test.go](../backend/media/media_connect_test.go) |
| `media_rooms_test.go` | [media/media_rooms_test.go](../backend/media/media_rooms_test.go) |
| `media_upgrade_test.go` | [media/media_upgrade_test.go](../backend/media/media_upgrade_test.go) |
| `mesh_test.go` | [integration/shield/mesh_test.go](../backend/integration/shield/mesh_test.go) |
| `mind_test.go` | [daily/mind_test.go](../backend/daily/mind_test.go) · [integration/daily/mind_test.go](../backend/integration/daily/mind_test.go) |
| `mind_voice_test.go` | [integration/daily/mind_voice_test.go](../backend/integration/daily/mind_voice_test.go) |
| `music_art_test.go` | [integration/music/music_art_test.go](../backend/integration/music/music_art_test.go) |
| `music_flow_test.go` | [music/music_flow_test.go](../backend/music/music_flow_test.go) |
| `music_relay_test.go` | [integration/music/music_relay_test.go](../backend/integration/music/music_relay_test.go) · [music/music_relay_test.go](../backend/music/music_relay_test.go) |
| `music_stream_test.go` | [integration/music/music_stream_test.go](../backend/integration/music/music_stream_test.go) · [music/music_stream_test.go](../backend/music/music_stream_test.go) |
| `music_test.go` | [integration/music/music_test.go](../backend/integration/music/music_test.go) |
| `narration_test.go` | [narration/narration_test.go](../backend/narration/narration_test.go) |
| `packages_test.go` | [integration/packages/packages_test.go](../backend/integration/packages/packages_test.go) |
| `passkeys_test.go` | [identity/passkeys_test.go](../backend/identity/passkeys_test.go) · [integration/identity/passkeys_test.go](../backend/integration/identity/passkeys_test.go) |
| `personal_experiments_test.go` | [daily/personal_experiments_test.go](../backend/daily/personal_experiments_test.go) |
| `planner_test.go` | [daily/planner_test.go](../backend/daily/planner_test.go) · [integration/daily/planner_test.go](../backend/integration/daily/planner_test.go) |
| `portal_address_test.go` | [portal_address_test.go](../backend/portal_address_test.go) |
| `preference_scope_test.go` | [profile/preference_scope_test.go](../backend/profile/preference_scope_test.go) |
| `privacy_test.go` | [integration/profile/privacy_test.go](../backend/integration/profile/privacy_test.go) · [profile/privacy_test.go](../backend/profile/privacy_test.go) |
| `profile_test.go` | [integration/profile/profile_test.go](../backend/integration/profile/profile_test.go) |
| `project_calendar_test.go` | [projects/project_calendar_test.go](../backend/projects/project_calendar_test.go) |
| `project_delete_test.go` | [projects/project_delete_test.go](../backend/projects/project_delete_test.go) |
| `quant_portfolio_test.go` | [worklab/quant_portfolio_test.go](../backend/worklab/quant_portfolio_test.go) |
| `quant_replay_test.go` | [worklab/quant_replay_test.go](../backend/worklab/quant_replay_test.go) |
| `receipts_ocr_test.go` | [finance/receipts_ocr_test.go](../backend/finance/receipts_ocr_test.go) |
| `receipts_test.go` | [finance/receipts_test.go](../backend/finance/receipts_test.go) · [integration/finance/receipts_test.go](../backend/integration/finance/receipts_test.go) |
| `recovery_test.go` | [integration/syncdata/recovery_test.go](../backend/integration/syncdata/recovery_test.go) |
| `release_channels_test.go` | [release_channels_test.go](../backend/release_channels_test.go) |
| `release_info_test.go` | [release_info_test.go](../backend/release_info_test.go) · [updates/release_info_test.go](../backend/updates/release_info_test.go) |
| `research_test.go` | [integration/research/research_test.go](../backend/integration/research/research_test.go) |
| `restore_test.go` |  |
| `retire_254_test.go` | [integration/workspace/retire_254_test.go](../backend/integration/workspace/retire_254_test.go) |
| `retired_apps_test.go` | [integration/workspace/retired_apps_test.go](../backend/integration/workspace/retired_apps_test.go) |
| `server_status_test.go` | [integration/workspace/server_status_test.go](../backend/integration/workspace/server_status_test.go) |
| `server_test.go` | [integration/workspace/server_test.go](../backend/integration/workspace/server_test.go) |
| `shield_test.go` | [integration/shield/shield_test.go](../backend/integration/shield/shield_test.go) |
| `source_notice_test.go` | [source_notice_test.go](../backend/source_notice_test.go) |
| `stock_test.go` | [integration/markets/stock_test.go](../backend/integration/markets/stock_test.go) · [markets/stock_test.go](../backend/markets/stock_test.go) |
| `toolbox_audio_test.go` | [toolbox/toolbox_audio_test.go](../backend/toolbox/toolbox_audio_test.go) |
| `toolbox_categories_test.go` | [toolbox/toolbox_categories_test.go](../backend/toolbox/toolbox_categories_test.go) |
| `toolbox_test.go` | [integration/toolbox/toolbox_test.go](../backend/integration/toolbox/toolbox_test.go) · [toolbox/toolbox_test.go](../backend/toolbox/toolbox_test.go) |
| `toolbox_workshop_test.go` | [toolbox/toolbox_workshop_test.go](../backend/toolbox/toolbox_workshop_test.go) |
| `wellbeing_270_test.go` | [daily/wellbeing_270_test.go](../backend/daily/wellbeing_270_test.go) · [integration/daily/wellbeing_270_test.go](../backend/integration/daily/wellbeing_270_test.go) |
| `wellbeing_test.go` | [daily/wellbeing_test.go](../backend/daily/wellbeing_test.go) · [integration/daily/wellbeing_test.go](../backend/integration/daily/wellbeing_test.go) |
| `whats_new_test.go` | [integration/updates/whats_new_test.go](../backend/integration/updates/whats_new_test.go) |
| `workspace_test.go` | [integration/workspace/workspace_test.go](../backend/integration/workspace/workspace_test.go) |
| `youtube_test.go` | [integration/media/youtube_test.go](../backend/integration/media/youtube_test.go) · [media/youtube_test.go](../backend/media/youtube_test.go) |

</details>

<details>
<summary>Additional files</summary>

| Directory | Files |
| --- | --- |
| `backend/` | [expenses.example.csv](../backend/expenses.example.csv) |
| `backend/cmd/shield/` | [diagnostics.go](../backend/cmd/shield/diagnostics.go) · [diagnostics_test.go](../backend/cmd/shield/diagnostics_test.go) · [filters.go](../backend/cmd/shield/filters.go) · [filters_test.go](../backend/cmd/shield/filters_test.go) · [link.go](../backend/cmd/shield/link.go) · [link_test.go](../backend/cmd/shield/link_test.go) · [lookup.go](../backend/cmd/shield/lookup.go) · [main.go](../backend/cmd/shield/main.go) · [mesh.go](../backend/cmd/shield/mesh.go) · [resolver.go](../backend/cmd/shield/resolver.go) |
| `backend/cmd/shieldlink/` | [broker_windows.go](../backend/cmd/shieldlink/broker_windows.go) · [broker_windows_test.go](../backend/cmd/shieldlink/broker_windows_test.go) · [desktop.go](../backend/cmd/shieldlink/desktop.go) · [desktop_test.go](../backend/cmd/shieldlink/desktop_test.go) · [main.go](../backend/cmd/shieldlink/main.go) · [managed_windows.go](../backend/cmd/shieldlink/managed_windows.go) |
| `backend/integration/fixtures/` | [stock.go](../backend/integration/fixtures/stock.go) |
| `backend/internal/finance/` | [accounts.go](../backend/internal/finance/accounts.go) · [accounts_test.go](../backend/internal/finance/accounts_test.go) · [budget.go](../backend/internal/finance/budget.go) · [budget_test.go](../backend/internal/finance/budget_test.go) · [calendar.go](../backend/internal/finance/calendar.go) · [certificate.go](../backend/internal/finance/certificate.go) · [certificate_test.go](../backend/internal/finance/certificate_test.go) · [egx.go](../backend/internal/finance/egx.go) · [equity.go](../backend/internal/finance/equity.go) · [equity261_test.go](../backend/internal/finance/equity261_test.go) · [equity_test.go](../backend/internal/finance/equity_test.go) · [exception_test.go](../backend/internal/finance/exception_test.go) · [finance26_test.go](../backend/internal/finance/finance26_test.go) · [finance_release_test.go](../backend/internal/finance/finance_release_test.go) · [finance_test.go](../backend/internal/finance/finance_test.go) · [metals.go](../backend/internal/finance/metals.go) · [metals_test.go](../backend/internal/finance/metals_test.go) · [mutate.go](../backend/internal/finance/mutate.go) · [record.go](../backend/internal/finance/record.go) · [schedule.go](../backend/internal/finance/schedule.go) · [snapshot.go](../backend/internal/finance/snapshot.go) · [stocks.go](../backend/internal/finance/stocks.go) |
| `backend/internal/foods/` | [embed.go](../backend/internal/foods/embed.go) |
| `backend/internal/platform/` | [bind.go](../backend/internal/platform/bind.go) |
| `backend/internal/shield/` | [model.go](../backend/internal/shield/model.go) · [revision_test.go](../backend/internal/shield/revision_test.go) |
| `backend/internal/testdb/` | [restore_test.go](../backend/internal/testdb/restore_test.go) |
| `backend/sql/` | [accounts.sql](../backend/sql/accounts.sql) · [app_storage.sql](../backend/sql/app_storage.sql) · [certificates.sql](../backend/sql/certificates.sql) · [cinema.sql](../backend/sql/cinema.sql) · [equity.sql](../backend/sql/equity.sql) · [journal.sql](../backend/sql/journal.sql) · [markets.sql](../backend/sql/markets.sql) · [music.sql](../backend/sql/music.sql) · [research.sql](../backend/sql/research.sql) · [retire_254.sql](../backend/sql/retire_254.sql) · [schema.sql](../backend/sql/schema.sql) · [snapshots.sql](../backend/sql/snapshots.sql) |

</details>
