# Как Волна выбирает DNS

Волна использует DNS over HTTPS (DoH). В «Браузере» правила обслуживает локальный прокси для выбранных доменов. В режиме «Windows» Волна проверяет доступность локального DNS и создаёт временные правила NRPT для выбранных категорий. Другие домены продолжают использовать штатный DNS. При остановке Волна убирает свои правила.

| Действие | Что проверяет Волна | Что меняется |
| --- | --- | --- |
| Пинг DNS | Три запроса для `example.com` у каждого профиля. Учитываются доля успешных ответов и медиана задержки. | Только результаты на экране |
| Только проверить | Ответы для контрольных доменов выбранных категорий | Предпросмотр |
| Проверить и применить | Повторная проверка перед установкой правил | Только выбранные категории |
| Автонастройка | Ответы для выбранных сервисов, сравнение с системой и повторный замер. Для затронутых сервисов дополнительно проверяется HTTPS. | Автоматические правила с подтверждённым выигрышем. Ручной выбор остаётся за пользователем. |

**Smart DNS может направлять соединения к отдельным сайтам через серверы своего оператора.** Такой сервис может видеть IP-адрес, домен и время соединения. Выбирайте оператора, которому доверяете. Эти профили доступны только вручную. Волна не использует их в режиме «Авто» или в качестве резерва. Проверка TLS остаётся включённой.

Обычный DNS не меняет внешний IP. Даже успешное подключение по HTTPS не проверяет вход, подписку, голос, воспроизведение или региональные условия сайта.

## Проверка каталога

Список профилей для интерфейса и ядра формируется из [одного справочника](../internal/dnsroute/directory.go). Для прямого подключения [транспорт](../internal/dnsroute/transport.go) использует известные адреса и проверяет сертификат по имени сервиса. При явно настроенном прокси Волна соблюдает его правила. Ошибка прокси не вызывает скрытый переход на прямое соединение.

Настройки пользователя не нужны для [проверки публичных DNS](../.github/workflows/dns.yml). Тест отправляет только имена `example.com`, `example.org` и `example.net`. Результат относится к сети тестовой машины.

## Каталог версии 1.1.1

В каталоге 35 профилей DNS. Несколько профилей с разными правилами фильтрации могут принадлежать одному оператору.

| Режим | Профили |
| --- | --- |
| Автоматический и ручной | Google, Cloudflare, Quad9, AdGuard без фильтра, Mullvad, Control D без фильтра, DigiGes, LibreDNS, UncensoredDNS, [DNS4EU](https://www.joindns4.eu/for-public), [CZ.NIC](https://www.nic.cz/en/domains/tools/odvr/), [DNS.SB](https://dns.sb/doh/), [Gcore](https://docs.gcore.com/dns/public-dns), [Freifunk München](https://dns-setup.ffmuc.net/) |
| Только ручной | [StormyCloud](https://www.stormycloud.org/encrypted-dns/), CIRA Private, [Wikimedia](https://meta.wikimedia.org/wiki/Wikimedia_DNS), Yandex DNS |
| Ручной с фильтрацией | OpenDNS, DNS4EU Protective, [dnsforge.de](https://dnsforge.de/), AdGuard Default и Family, Yandex Safe и Family, CleanBrowsing Security, Control D Ads, [dnsdoh.art](https://dnsdoh.art/) |
| Smart DNS, только ручной | [GeoHide, GeoHide EU и GeoHide US](https://geohide.ru/), [Malw.link](https://info.dns.malw.link/setup), [Comss.one](https://www.comss.ru/page.php?id=7315), [DNS-AI](https://dns-ai.ru/), [Bezmezhau](https://bezmezhau.com/en/setup) |

**Перед выбором сервиса** откройте «DNS по категориям», укажите область «Браузер» или «Windows», выберите провайдера для одной категории и нажмите «Только проверить». Если ответы получены, нажмите «Проверить и применить». Проверьте нужный сайт или приложение. При ошибке нажмите «Отключить DNS Волны» или верните категорию в «Авто» и примените изменения. Операторы могут менять ограничения, политику журналирования и фильтры. В частности, Quad9 может блокировать вредоносные домены, Comss предупреждает об ограничениях для ИИ, а Bezmezhau — о возможной недоступности из России.

### Как проверяли

14 декабря 2026 года сверили [список Zapret GUI](https://github.com/zapret-discordyoutube/zapretgui/blob/3d4778f97cdb965fc82e34648a97c1325d942eae/src/dns/dns_providers.py) с документацией и проверили клиентом Волны 36 профилей, включая старые. В [первом](https://github.com/byShadow64/volna/actions/runs/49250330342) и [повторном](https://github.com/byShadow64/volna/actions/runs/49250722000) прогонах Windows по 34 профиля получили все три ответа. У 26 новых профилей результат в обоих прогонах составил 3 из 3. Через облачный HTTP-прокси набор доступных серверов отличался.

- У [Mullvad](https://mullvad.net/en/help/dns-over-https-and-dns-over-tls) в этих двух прогонах ответов не было. Его сохранили для совместимости с ручными настройками. В [предыдущем прогоне](https://github.com/byShadow64/volna/actions/runs/49220651337) он прошёл 13 из 13 проверок. В автоподборе учитываются только текущие результаты.
- AstraCat не ответил в четырёх прогонах. [Surfshark](https://surfshark.com/blog/surfshark-retires-public-dns) объявил о прекращении работы публичного DNS. [DNS.Watch](https://dns.watch/) и UltraDNS не добавлены без подтверждённых публичных адресов DoH для этих профилей. Для BI.ZONE не использовали адрес со сторонним идентификатором.
- [DNS-AI обновил адреса](https://github.com/confeden/DNS-AI/blob/23fadf5620550d9590bebddadd3a81b722287ab5/endpoints.json). У некоторых операторов адрес обычного DNS отличается от адреса HTTPS. Волна хранит адреса HTTPS и не переключается на открытые запросы при ошибке защищённого DNS.

### Почему скорость DNS не гарантирует работу сайта

В [пользовательских замерах на Windows](https://github.com/Mahiron-hq/ai-dns/issues/1) быстрый DNS иногда не давал открыть ни один из проверяемых сервисов. [Пользователи GeoHide](https://github.com/StressOzz/Zapret-Manager/issues/1293) описывают разные результаты, а [в обсуждении Malw.link](https://github.com/ImMALWARE/dns.malw.link/issues/102) веб-версия и голосовой ввод работали по-разному. Эти отчёты помогают выбрать сценарии проверки. Для вашей сети решают измерения на вашем компьютере.

Когда по тайм-ауту выбывает один автоматический кандидат, Волна исключает оставшиеся запросы только для этого провайдера и этой категории. Другие категории проверяются независимо. В фоновом восстановлении Волна сохраняет уже включённые ручные правила. Ранее не применённый ручной выбор повторно по собственной инициативе не устанавливает.

## DNS selection in English

The Ping button sends three lookups for `example.com` to each listed profile. It does not install any rules. Auto compares eligible resolvers twice during tuning and checks HTTPS on affected services. Manual choices are exclusive. **Smart DNS may route traffic for some sites through the provider's infrastructure.** It is never selected automatically or as a backup. A successful DNS lookup does not confirm sign-in or regional availability.

The directory includes 35 profiles. Fourteen are eligible for automatic selection and 21 require explicit selection. The two linked Windows runs tested the same 36 candidates. All 26 new profiles included in the release returned three out of three answers in each run. Conditions vary by provider and network.
