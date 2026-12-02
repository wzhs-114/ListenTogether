<!-- Printed sleeve and record: decorative artwork, never room or playback data. -->
<template>
  <svg viewBox="0 0 246 142" class="sleeve-art" aria-hidden="true" focusable="false">
    <defs>
      <linearGradient id="vinyl" x1="0" x2="1" y2=".9"><stop stop-color="#171d30"/><stop offset=".4" stop-color="#4b4657"/><stop offset=".52" stop-color="#202234"/><stop offset=".82" stop-color="#38374a"/><stop offset="1" stop-color="#171d30"/></linearGradient>
      <linearGradient id="paper" x2="1" y2="1"><stop stop-color="#ffe4cd"/><stop offset=".65" stop-color="#f6b497"/><stop offset="1" stop-color="#e88c74"/></linearGradient>
      <clipPath id="sleeve"><rect width="109" height="109" rx="5"/></clipPath>
    </defs>
    <g transform="rotate(-10 140 74)">
      <circle cx="163" cy="74" r="55" fill="url(#vinyl)"/>
      <g fill="none" stroke="#b4a5b1" stroke-opacity=".3" stroke-width=".8">
        <circle v-for="r in [27,30,33,36,39,42,45,48,51]" :key="r" cx="163" cy="74" :r="r"/>
      </g>
      <circle cx="163" cy="74" r="20" fill="#ea8065"/><circle cx="163" cy="74" r="15" fill="none" stroke="#282333" stroke-opacity=".4"/>
      <circle cx="163" cy="74" r="3.2" fill="#292737"/>
      <g transform="translate(46 19)" clip-path="url(#sleeve)">
        <rect width="109" height="109" fill="url(#paper)"/>
        <g fill="none" stroke="#9b4b42" stroke-width="1" opacity=".68">
          <ellipse v-for="n in 14" :key="n" :cx="39+n*3" cy="88" :rx="14+n*2.25" ry="48" transform="rotate(34 57 85)"/>
        </g>
        <path d="M10 13h25m-25 4h13" stroke="#833e34" stroke-width="2"/>
        <circle cx="91" cy="17" r="6" fill="#b25a46"/>
      </g>
    </g>
  </svg>
</template>
