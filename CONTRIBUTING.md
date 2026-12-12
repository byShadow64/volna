# Участие в разработке

## Сообщить о проблеме

Проверьте [открытые обсуждения](https://github.com/byShadow64/volna/issues). В [сообщении об ошибке](https://github.com/byShadow64/volna/issues/new?template=troubleshooting.yml) укажите версии Windows и Волны, режим и шаги для воспроизведения. Если не работает видео, уточните, открывается ли YouTube в отдельном окне и запускается ли проигрыватель.

Обсуждения публичны. Скройте адрес PAC, IP-адреса, имена пользователей и данные учётных записей. Из отчёта JSON приложите только строки, относящиеся к сбою. Об уязвимостях сообщайте [конфиденциально](SECURITY.md).

## Предложить изменение

В [предложении](https://github.com/byShadow64/volna/issues/new?template=feature.yml) опишите задачу и ожидаемый результат. В pull request укажите, что изменилось и как это проверили. Разделяйте результаты имитации сети и проверок на реальном подключении.

## Проверить код

Для [сборки и тестов](.github/workflows/ci.yml) нужны Go 1.26.12, .NET SDK 10.0.405 и доступ к модулям Go и пакетам NuGet. Запустите команды из корня репозитория.

```sh
go mod verify
go vet ./...
go test ./...
go run ./scripts/build.go -stage
python3 -B scripts/test_package.py
```

- После изменения ядра пересоберите оба файла. При запуске `Volna.exe` проверяет SHA-256 ядра.
- Для [релизного архива](README.md#сборка) уберите `-stage`. Проверьте собранный ZIP командой `python3 -I scripts/check_package.py --compare-build --tag v0.2.9`, указав версию из `scripts/build.go`. В Linux запустите `go test -race ./...`.
- При изменении автонастройки добавьте контрольные замеры в [тесты подбора](internal/tune/tune_test.go). Для DNS проверьте отказ сервера и снятие правил.

### Окно и движок Windows

Запустите `dist\Volna.exe`. Проверьте настройки подключения и DNS, затем выберите **× → Остановить и закрыть**. Оба процесса должны завершиться. Для изменений интерфейса укажите масштаб экрана и версию Windows.

[Проверка окна](scripts/check-desktop.ps1) сохраняет снимки в `dist/ui-smoke/`.

```powershell
powershell.exe -NoProfile -STA -File .\scripts\check-desktop.ps1
```

Проверьте параметры профилей официальным движком. Тест использует `--dry-run` без перехвата трафика.

```powershell
$env:VOLNA_WINDOWS_ENGINE = Join-Path $env:TEMP ("volna-" + [guid]::NewGuid())
go run ./cmd/fetch-engine $env:VOLNA_WINDOWS_ENGINE
go test -count=1 -run TestWindowsEngine -v ./internal/profiles
```

## Проверить подключение в Windows

[Windows connectivity](.github/workflows/connectivity.yml) проверяет последний выпуск с Edge и реальными DNS-серверами на одноразовой машине GitHub Actions. Флаг `system=true` включает проверку системного профиля с драйвером. Нужны GitHub CLI и права на запуск процесса.

```sh
gh workflow run connectivity.yml --ref main -f system=true
```

Чтобы собрать ядро из ветки `main`, добавьте `-f source=true`. Результаты в сводке запуска относятся к сети GitHub.

Проверка DNS моделирует отказ разрешения имён только в изолированных профилях Edge. Тест WebRTC использует два локальных узла, тестовый аудиосигнал и кадры, созданные в памяти. Он не подключается к голосовому серверу Discord. Для теста обновлений клиент проверяет опубликованный архив без его запуска.

[Архитектура и протокол управления](docs/ARCHITECTURE.md)
