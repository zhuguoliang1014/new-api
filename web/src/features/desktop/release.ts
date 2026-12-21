/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
export function desktopRelease(version?: string) {
  if (
    typeof version !== 'string' ||
    !/^\d{1,9}\.\d{1,9}\.\d{1,9}$/.test(version)
  ) {
    return null
  }

  const [major, minor, patch] = version.split('.').map(Number)
  const since = (build: number) =>
    major > 0 || minor > 1 || (minor === 1 && patch >= build)
  const root = `https://aiproxycode.com/static/desktop/${version}`
  const file = (suffix: string) => {
    const download = `AiProxy-${version}-${suffix}`
    return { href: `${root}/${download}`, download }
  }

  return {
    version,
    hasSkills: since(7),
    checksums: `${root}/SHA256SUMS.txt`,
    setup: file('Windows-x64-Setup.exe'),
    portable: file('Windows-x64-Portable.zip'),
    mac: since(5)
      ? [
          {
            name: 'Apple Silicon',
            cpu: 'arm64',
            file: file('macOS-AppleSilicon.dmg'),
          },
          { name: 'Intel', cpu: 'x86_64', file: file('macOS-Intel.dmg') },
        ]
      : [
          {
            name: 'Universal',
            cpu: 'Apple Silicon · Intel',
            file: file('macOS-Universal.dmg'),
          },
        ],
  }
}

export type DesktopRelease = NonNullable<ReturnType<typeof desktopRelease>>
