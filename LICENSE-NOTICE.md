# Linetta License Notice

Copyright (C) 2026 devlikebear

Linetta is licensed under the GNU Affero General Public License version 3
only (`AGPL-3.0-only`). See [LICENSE](LICENSE) for the full license text.

This license choice is intended to keep the community edition inspectable,
modifiable, and shareable while still allowing the project maintainer to
offer paid official builds, update channels, support, hosted or sync services,
and separately licensed commercial editions.

## Commercial Licensing

The copyright holder may offer Linetta under separate commercial terms for
users or organizations that need proprietary redistribution, private forks,
commercial embedding, custom support, or different compliance terms.

To discuss commercial licensing, contact the project maintainer through the
official GitHub repository: <https://github.com/devlikebear/linetta>.

## Scope

The AGPL license applies to Linetta source code in this repository unless a
file says otherwise. It does not grant rights to third-party dependencies
beyond their own licenses, and it does not grant trademark rights in the
Linetta name, logos, official release channels, or other branding.

Official paid builds and services may include conveniences such as signing,
notarization, automatic updates, managed backup or sync, support, and premium
features. Those paid offerings do not remove the AGPL rights granted for the
community source code in this repository.

## Code taken from TARS

The following engine packages were taken from TARS
(<https://github.com/devlikebear/tars>, v0.77.1) when that project was
archived, and are maintained here since:

- `engine/internal/llm` (from `pkg/llm`, with `internal/auth`,
  `internal/llmdefaults` and `internal/testutil`)
- `engine/internal/toolschema` (from `pkg/toolschema`)
- `engine/internal/webtools` (from `pkg/tools`, with `internal/aside` and
  `internal/exepath`)
- `engine/internal/companion/legacyexp` (from `pkg/memory`, with
  `internal/textutil`)

TARS was released under the MIT License, reproduced below.

```text
MIT License

Copyright (c) 2026 TARS devlikebear

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.
```

## Fonts

The desktop app ships Pretendard (Copyright (c) 2021 Kil Hyung-jin) and
MaruBuri ((c) NAVER Corp., NAVER Cultural Foundation Corp.), unmodified, under
the SIL Open Font License 1.1. The license text travels with the app as
[`fonts-OFL.txt`](apps/desktop/public/fonts-OFL.txt).
