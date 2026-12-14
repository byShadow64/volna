# Волна 1.1.0

[English](#volna-110) · [История версий](../CHANGELOG.md) · [Архитектура](ARCHITECTURE.md) · [Проверки Windows](https://github.com/byShadow64/volna/actions/workflows/connectivity.yml)

В 1.1.0 можно увидеть, что изменилось после автонастройки, и узнать, почему отдельная проверка не прошла. Фоновое восстановление действует только для автоматического профиля.

| Возможность | Как работает | Проверки |
| --- | --- | --- |
| [Выбор всех сервисов](ARCHITECTURE.md#сравнение-профилей) | Если один маршрут ухудшился, Волна может вернуть его прежнюю настройку и один раз перепроверить весь набор. Лимит ручной автонастройки зависит от числа адресов и составляет от трёх до шести минут. | [17 сервисов](../internal/app/all_services_test.go) и [очередь запросов](../internal/probe/media_test.go) |
| [Сравнение до и после](ARCHITECTURE.md#результаты-автонастройки) | В «Диагностике» остаются до восьми сравнений текущей сети за сеанс. Доступность считается по всем узлам, изменение задержки — по ответившим в обоих замерах. | [Сопоставление узлов](../internal/app/impact_test.go) |
| [Раннее предупреждение](ARCHITECTURE.md#наблюдение-за-подключением) | При росте задержки или повторных ошибках Волна проверяет связь чаще. Для смены маршрута нужно отдельное подтверждение. | [Рост задержки и одиночные всплески](../internal/app/risk_test.go) |
| [Резервный маршрут](ARCHITECTURE.md#резервные-маршруты) | Проверенный вариант хранится до часа. Перед заменой Волна повторяет замеры и проверяет результат на всех выбранных сервисах. | [Выбор и отклонение резерва](../internal/app/reserve_test.go) |
| [Память сетей](ARCHITECTURE.md#быстрая-проверка-и-память-сетей) | До четырёх вариантов для каждой из 20 сетей. При возврате в знакомую сеть нужны свежие замеры. Историю можно удалить в настройках. | [Перезапуск и очистка](../internal/app/memory_choices_test.go) |
| [Диагностика по сервисам](ARCHITECTURE.md#качество-связи) | При выборе «Не знаю причину» Волна проверяет и страницу плеера YouTube. Подсказки различают запрос CAPTCHA и сбой связи. Ручной тест UDP сравнивает до пяти замеров на одном адресе Cloudflare. | [Подсказки](../scripts/check-diagnosis.ps1) и [UDP](../scripts/check-call.ps1) |

Перед выпуском Windows CI [проверяет переход с 1.0.0](../scripts/check-upgrade-candidate.ps1) на текущую сборку. Для проверки уже опубликованных архивов есть [отдельный сценарий](../.github/workflows/upgrade.yml).

### Что проверить дальше

- **На разных сетях.** Сравнить 1.0.0 и 1.1.0 у нескольких провайдеров на одинаковых наборах сервисов. Измерить время восстановления, доступность и число лишних переключений за час.
- **В приложениях.** Сопоставить результаты с воспроизведением видео, звонком в Discord и входом в приложения ИИ. Ответы тестового сервера UDP не подтверждают качество звонка.
- **При установке.** Для подписи исполняемых файлов Windows по стандарту Authenticode нужен сертификат издателя или доступ к службе подписи. [Проверка обновлений](../SECURITY.md#обновления) описана отдельно.

### Волна 1.0.0

[Итоги версии 1.0.0](https://github.com/byShadow64/volna/blob/v1.0.0/docs/ROADMAP.md) · [Пример проверки YouTube](quality.png) · [Пример отметки звонка](quality-discord.png)

## Volna 1.1.0

[Русский](#волна-110) · [User guide](../README.en.md) · [Windows checks](https://github.com/byShadow64/volna/actions/workflows/connectivity.yml)

Version 1.1.0 shows what changed after auto-tuning and explains individual check results. Background recovery only applies to automatic profiles.

| Feature | Behavior | Tests |
| --- | --- | --- |
| Selecting all services | If one route gets worse, Volna can restore its previous setting and retest the entire selection once. When you start auto-tuning, the time limit ranges from three to six minutes depending on the number of targets. | [17 services](../internal/app/all_services_test.go) and [request queue](../internal/probe/media_test.go) |
| Before and after | Diagnostics keeps up to eight comparisons for the current network during a session. Availability covers all targets. Latency compares targets that responded in both checks. | [Matching targets](../internal/app/impact_test.go) |
| Early warnings | Rising latency or recurring failures prompt earlier checks. Changing a route requires separate confirmation. | [Trends and isolated spikes](../internal/app/risk_test.go) |
| Standby routes | Volna keeps a tested alternative for up to an hour. It takes fresh measurements and verifies all selected services before switching. | [Standby selection and rejection](../internal/app/reserve_test.go) |
| Network memory | Volna keeps up to four selections per network for up to 20 networks. It checks saved choices again before applying them. You can clear the history in Settings. | [Restart and cleanup](../internal/app/memory_choices_test.go) |
| Service diagnostics | Selecting “Not sure” adds a YouTube player page check. Guidance distinguishes CAPTCHA prompts from connection errors. Manual UDP tests compare up to five runs against the same Cloudflare address. | [Guidance](../scripts/check-diagnosis.ps1) and [UDP](../scripts/check-call.ps1) |

Windows CI [tests the upgrade from 1.0.0](../scripts/check-upgrade-candidate.ps1) to the current build. A [separate workflow](../.github/workflows/upgrade.yml) tests published releases.

### Next steps

- **Across providers.** Compare 1.0.0 and 1.1.0 on matching service sets. Measure recovery time, availability and unnecessary switches per hour.
- **In apps.** Compare diagnostic results with video playback, Discord calls and sign-in to AI apps. UDP replies from the test server cannot confirm call quality.
- **During installation.** Authenticode signing for Windows executables requires a publisher certificate or access to a signing service. [Update verification](../SECURITY.md#обновления) is a separate check.

### Volna 1.0.0

[Version 1.0.0 results](https://github.com/byShadow64/volna/blob/v1.0.0/docs/ROADMAP.md#volna-100) · [YouTube test example](quality-dark-en.png) · [Discord call rating example](quality-discord-dark-en.png)
