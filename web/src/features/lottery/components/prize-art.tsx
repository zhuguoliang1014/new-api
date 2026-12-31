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
import creditsDouble from '../assets/credits-double.webp'
import creditsStack from '../assets/credits-stack.webp'
import credits from '../assets/credits.webp'
import passPlus from '../assets/pass-plus.webp'
import pass from '../assets/pass.webp'

export function PrizeArt(props: {
  subscription: boolean
  featured?: boolean
  quota: number
  quotaPerUnit?: number
}) {
  const units = props.quota / (props.quotaPerUnit || 500000)
  let artwork = credits
  if (props.subscription) artwork = props.featured ? passPlus : pass
  else if (units >= 10) artwork = creditsStack
  else if (units >= 5) artwork = creditsDouble

  return (
    <img
      className='lottery-gift'
      alt=''
      draggable={false}
      src={artwork}
      width='416'
      height='312'
    />
  )
}
