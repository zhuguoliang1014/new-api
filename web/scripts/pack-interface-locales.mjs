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
import { readFileSync } from 'node:fs'
import { join } from 'node:path'

// Store English source strings once. Chinese values use the same key order,
// while actual English translations and Chinese-only keys are stored separately.
function packNamespace(english, chinese) {
  const keys = Object.keys(english)
  const englishOverrides = Object.fromEntries(
    Object.entries(english).filter(([key, value]) => key !== value)
  )
  const missingChinese = []
  const chineseValues = keys.map((key, index) => {
    if (Object.hasOwn(chinese, key)) return chinese[key]
    missingChinese.push(index)
    return null
  })
  const chineseExtras = Object.fromEntries(
    Object.entries(chinese).filter(([key]) => !Object.hasOwn(english, key))
  )
  return [keys, englishOverrides, chineseValues, missingChinese, chineseExtras]
}

function unpackNamespace([
  keys,
  englishOverrides,
  chineseValues,
  missingChinese,
  chineseExtras,
]) {
  const english = Object.create(null)
  const chinese = Object.create(null)
  for (const [index, key] of keys.entries()) {
    english[key] = key
    chinese[key] = chineseValues[index]
  }
  for (const index of missingChinese) delete chinese[keys[index]]
  Object.assign(english, englishOverrides)
  Object.assign(chinese, chineseExtras)
  return [english, chinese]
}

export default function packInterfaceLocales() {
  const readLocale = (language) => {
    const filename = join(this.context, 'locales', `${language}.json`)
    this.addDependency(filename)
    return JSON.parse(readFileSync(filename, 'utf8'))
  }
  const translation = packNamespace(
    readLocale('en').translation,
    readLocale('zh').translation
  )
  const local = packNamespace(
    readLocale('local-en').local,
    readLocale('local-zh').local
  )

  return `
    ${unpackNamespace.toString()}
    const [translation, local] = JSON.parse(${JSON.stringify(JSON.stringify([translation, local]))});
    const [enTranslation, zhTranslation] = unpackNamespace(translation);
    const [enLocal, zhLocal] = unpackNamespace(local);
    export const resources = {
      en: { translation: enTranslation, local: enLocal },
      zhCN: { translation: zhTranslation, local: zhLocal },
    };
  `
}
