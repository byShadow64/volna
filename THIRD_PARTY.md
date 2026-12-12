# Сторонние компоненты

[Скачать исходный код WinDivert и Cygwin для 0.3.0](https://github.com/byShadow64/volna/tree/v0.3.0/licenses/source) · [Условия распространения и исходный код](#исходный-код-системных-компонентов)

[WinDivert and Cygwin corresponding source, build recipe and checksums](https://github.com/byShadow64/volna/tree/v0.3.0/licenses/source) · [Licenses and notices](licenses/winws2-notices.txt)

## Приложение Windows

Графический интерфейс `Volna.exe` использует WPF из установленной в Windows среды
[.NET Framework 4.8](https://dotnet.microsoft.com/download/dotnet-framework/net48)
или 4.8.1. Среда .NET Framework поставляется отдельно от Волны.

В сетевое ядро `app/Volna.Core.exe` входят стандартная библиотека и среда выполнения
[Go](https://go.dev/), [golang.org/x/net](https://pkg.go.dev/golang.org/x/net@v0.65.0), [golang.org/x/sys](https://pkg.go.dev/golang.org/x/sys@v0.51.0) и [golang.org/x/text](https://pkg.go.dev/golang.org/x/text@v0.45.0).
Для них действует [лицензия BSD-3-Clause](licenses/go.txt). При распространении
сборки сохраняйте этот текст вместе с программой.

Для проверки пользовательских доменов библиотека `golang.org/x/net/publicsuffix`
использует [Public Suffix List](https://publicsuffix.org/list/).
[Исходный список](https://github.com/publicsuffix/list/blob/d6c92f1bbb7433e5db7b8405c25d4035fb8ff376/public_suffix_list.dat)
распространяется по [лицензии MPL 2.0](https://mozilla.org/MPL/2.0/).

## Инструменты сборки

[Сценарий сборки](scripts/build.go) использует Go 1.26.12 и .NET SDK 10.0.405.
Он получает два пакета через NuGet и проверяет SHA-256 каждого пакета перед распаковкой.
В готовый ZIP эти инструменты не входят.

| Пакет | Назначение | Условия использования |
| --- | --- | --- |
| [Microsoft.Net.Compilers.Toolset 5.0.0](https://www.nuget.org/packages/Microsoft.Net.Compilers.Toolset/5.0.0) | Компилятор C# Roslyn | [MIT](https://licenses.nuget.org/MIT) |
| [Microsoft.NETFramework.ReferenceAssemblies.net48 1.0.3](https://www.nuget.org/packages/Microsoft.NETFramework.ReferenceAssemblies.net48/1.0.3) | Эталонные сборки .NET Framework 4.8 | [Лицензия Microsoft](https://github.com/Microsoft/dotnet/blob/master/LICENSE) |

## Автономный системный движок

Начиная с 0.3.0 при сборке Волны из [zapret2 v1.0.8](https://github.com/bol-van/zapret2/releases/tag/v1.0.8)
извлекаются только шесть файлов для Windows x64. Они встроены в `app/Volna.Core.exe`.
Программа устанавливает их в отдельную папку при подготовке системного профиля.
На компьютере пользователя для этого не нужен доступ к GitHub. Браузерный режим
не загружает системный драйвер.

При сборке проверяется SHA-256 исходного архива `zapret2-v1.0.8.zip`
(`f2b84934a72536ec0ab4fdf71881a7d596ba67aef3f241dc8c9bc6260e534dd2`).
Список файлов с размерами и контрольными суммами
[определён в ядре](internal/bundle/bundle.go).
Эти проверки повторяются перед записью и перед запуском движка.
Для сборки без повторного скачивания движка можно указать путь к этому
архиву в переменной окружения `VOLNA_TEST_ARCHIVE`.

| Компонент | Условия и исходный код |
| --- | --- |
| `winws2.exe`, `zapret-lib.lua`, `zapret-antidpi.lua` | [zapret2 v1.0.8](https://github.com/bol-van/zapret2/tree/v1.0.8), [MIT](licenses/zapret2.txt) |
| `WinDivert.dll`, `WinDivert64.sys` | [WinDivert 2.2.2](https://github.com/basil00/WinDivert/tree/v2.2.2), в составе Волны распространяется по LGPLv3. В [оригинальной лицензии](https://github.com/basil00/WinDivert/blob/v2.2.2/LICENSE) также доступен вариант GPLv2 |
| `cygwin1.dll` | [Cygwin 3.4.10-1](https://cygwin.com/licensing.html), LGPLv3 или более поздняя версия с исключением для компоновки |

В состав winws2 входят [OpenResty LuaJIT2](https://github.com/openresty/luajit2/tree/v2.1-20250826)
и [zlib 1.3.1](https://github.com/madler/zlib/tree/v1.3.1).
Тексты применимых лицензий, включая LGPLv3 и GPLv3, условия Cygwin и уведомления
Newlib прилагаются в файле [winws2-notices.txt](licenses/winws2-notices.txt).

## Исходный код системных компонентов

Архивы исходного кода, сценарий сборки Cygwin и
[контрольные суммы](https://github.com/byShadow64/volna/blob/v0.3.0/licenses/source/SHA256SUMS)
доступны в репозитории Волны вместе с исходным кодом выпуска.
Установщик их не загружает.

| Файл для скачивания | Происхождение |
| --- | --- |
| [WinDivert-2.2.2.tar.gz](https://raw.githubusercontent.com/byShadow64/volna/v0.3.0/licenses/source/WinDivert-2.2.2.tar.gz) | [WinDivert 2.2.2, исходники и файлы сборки](https://github.com/basil00/WinDivert/tree/1789526ecfb9ff5397c94f9f54c1a3dc2fb60440) |
| [newlib-cygwin-3.4.10.tar.gz](https://raw.githubusercontent.com/byShadow64/volna/v0.3.0/licenses/source/newlib-cygwin-3.4.10.tar.gz) | [newlib-cygwin, тег cygwin-3.4.10](https://github.com/mirror/newlib-cygwin/tree/89a1e4a573d40b233011402f42630b970ff71291) |
| [cygwin.cygport](https://raw.githubusercontent.com/byShadow64/volna/v0.3.0/licenses/source/cygwin.cygport) | [Рецепт сборки Cygwin 3.4.10-1](https://cygwin.com/cgit/cygwin-packages/cygwin/tree/cygwin.cygport?id=0f69725fa2f27510fe5992e852c5a13d4d246e34), `GIT_REV=cygwin-3.4.10-0-g89a1e4a573d4` |

### Особенности сборки WinDivert

Волна использует файлы из zapret2 без изменений. Драйвер `WinDivert64.sys`
побайтно совпадает с файлом из [WinDivert-2.2.2-A.zip](https://github.com/basil00/WinDivert/releases/tag/v2.2.2)
для x64. Библиотека `WinDivert.dll` в zapret2 отличается от x64-версии
из того же выпуска двумя байтами заголовка PE. Включён флаг `DYNAMIC_BASE`,
обновлена контрольная сумма. Исходный код функций DLL не меняется.

| Смещение с нуля | Поле | Исходный байт | Байт в поставке |
| --- | --- | --- | --- |
| 216 | `CheckSum` | `9c` | `dc` |
| 222 | `DllCharacteristics` | `00` | `40` |

Контрольные суммы SHA-256 двух вариантов DLL

- WinDivert 2.2.2-A x64 — `c1e060ee19444a259b2162f8af0f3fe8c4428a1c6f694dce20de194ac8d7d9a2`.
- zapret2 v1.0.8 x64 — `16abd6a029e65557c6a309bea7b13bf81fff4e193567582e1cddbf6719f323e0`.
