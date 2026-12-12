# Сторонние компоненты

## Приложение Windows

Графический интерфейс `Volna.exe` использует WPF из установленной в Windows среды
[.NET Framework 4.8](https://dotnet.microsoft.com/download/dotnet-framework/net48)
или 4.8.1. Среда .NET Framework поставляется отдельно от Волны.

В сетевое ядро `app/Volna.Core.exe` входят стандартная библиотека и среда выполнения
[Go](https://go.dev/), [golang.org/x/net](https://pkg.go.dev/golang.org/x/net@v0.65.0) и [golang.org/x/sys](https://pkg.go.dev/golang.org/x/sys@v0.51.0).
Для них действует [лицензия BSD-3-Clause](licenses/go.txt). При распространении
сборки сохраняйте этот текст вместе с программой.

## Инструменты сборки

[Сценарий сборки](scripts/build.go) использует Go 1.26.12 и .NET SDK 10.0.405.
Он получает два пакета через NuGet и проверяет SHA-256 каждого пакета перед распаковкой.
В готовый ZIP эти инструменты не входят.

| Пакет | Назначение | Условия использования |
| --- | --- | --- |
| [Microsoft.Net.Compilers.Toolset 5.0.0](https://www.nuget.org/packages/Microsoft.Net.Compilers.Toolset/5.0.0) | Компилятор C# Roslyn | [MIT](https://licenses.nuget.org/MIT) |
| [Microsoft.NETFramework.ReferenceAssemblies.net48 1.0.3](https://www.nuget.org/packages/Microsoft.NETFramework.ReferenceAssemblies.net48/1.0.3) | Эталонные сборки .NET Framework 4.8 | [Лицензия Microsoft](https://github.com/Microsoft/dotnet/blob/master/LICENSE) |

## Что загружается отдельно

По запросу пользователя Volna скачивает архив [zapret2 v1.0.8](https://github.com/bol-van/zapret2/releases/tag/v1.0.8)
из репозитория bol-van. Контрольная сумма SHA-256 файла `zapret2-v1.0.8.zip`
равна `f2b84934a72536ec0ab4fdf71881a7d596ba67aef3f241dc8c9bc6260e534dd2`.
Из архива используются отдельные файлы для Windows x64 и сценарии Lua.

| Компонент | Исходный код и лицензия |
| --- | --- |
| winws2.exe и сценарии Lua проекта zapret2 | [bol-van/zapret2](https://github.com/bol-van/zapret2/tree/v1.0.8), [MIT](licenses/zapret2.txt) |
| WinDivert.dll и WinDivert64.sys | [WinDivert 2.2.2](https://github.com/basil00/WinDivert/tree/v2.2.2), [LGPLv3 или GPLv2](https://github.com/basil00/WinDivert/blob/v2.2.2/LICENSE) |
| cygwin1.dll | [Cygwin 3.4.10](https://cygwin.com/git/?p=newlib-cygwin.git;a=tree;hb=refs/tags/cygwin-3.4.10), сборка 3.4.10-1, [LGPLv3 или более поздняя версия с исключением для компоновки](https://cygwin.com/licensing.html) |

В архиве zapret2 драйвер `WinDivert64.sys` совпадает с файлом из
[WinDivert-2.2.2-A.zip](https://github.com/basil00/WinDivert/releases/tag/v2.2.2)
для x64. В `WinDivert.dll` отличаются два байта заголовка PE. Установлен флаг
`DYNAMIC_BASE` и изменено поле `CheckSum`. Поэтому для проверки DLL используется
SHA-256 из сборки zapret2.

В winws2 входят [OpenResty LuaJIT2](https://github.com/openresty/luajit2/tree/v2.1-20250826)
и [zlib 1.3.1](https://github.com/madler/zlib/tree/v1.3.1). Лицензии и уведомления
для этих и других компонентов собраны в [winws2-notices.txt](licenses/winws2-notices.txt).

## При подготовке автономной сборки

Если вы распространяете файлы движка вместе с Volna, проверьте условия каждой
лицензии. В частности, для WinDivert и Cygwin потребуется приложить тексты
применимых лицензий и обеспечить доступ к соответствующим исходникам с учётом
изменений и способа распространения. Ссылки выше помогают найти проекты.
Сами по себе они не гарантируют выполнение этих условий.
