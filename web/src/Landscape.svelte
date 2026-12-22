<script lang="ts">
  // Seeded positions keep the view still when the form updates.
  function scatter(count: number, seed: number) {
    const random = () => ((seed = (seed * 16807) % 2147483647) / 2147483647)
    return Array.from({ length: count }, () => ({ x: random(), y: random(), z: random() }))
  }
  const stars = scatter(135, 70)
  const forest = scatter(110, 372)
  const snow = scatter(108, 99)
</script>

<svg class="landscape" aria-hidden="true" viewBox="0 0 1440 960" preserveAspectRatio="xMidYMid slice">
  <defs>
    <linearGradient id="sky" x2="0" y2="1">
      <stop stop-color="#0b2249"/><stop offset=".36" stop-color="#315887"/>
      <stop offset=".61" stop-color="#c1d7e8"/><stop offset="1" stop-color="#f7e3d5"/>
    </linearGradient>
    <linearGradient id="slope" x2=".2" y2="1">
      <stop stop-color="#afcde3"/><stop offset="1" stop-color="#527fa5"/>
    </linearGradient>
    <radialGradient id="light">
      <stop stop-color="#ffeac1" stop-opacity=".8"/><stop offset="1" stop-color="#fff0b9" stop-opacity="0"/>
    </radialGradient>
    <radialGradient id="halo">
      <stop stop-color="#fff9ee" stop-opacity=".43"/><stop offset="1" stop-color="#e0f5ff" stop-opacity="0"/>
    </radialGradient>
    <g id="pine">
      <path fill="currentColor" d="M0 0L-7 27 -4 26 -13 46 -7 44 -19 68 -12 65 -24 91 -2 86 -2 100 3 100 3 86 24 91 12 65 19 68 7 44 13 46 4 26 7 27Z"/>
      <path d="M0 1L-8 27 -2 22 1 25ZM-4 28L-14 47 -4 41 3 44ZM-6 46L-20 69 -8 64 -1 57 8 64ZM-10 66L-25 91 -16 86 -2 75 12 83Z" fill="#bdd9ef" opacity=".66"/>
    </g>
    <g id="house">
      <path d="M0 32V70H106V30L78 0H30Z" fill="#213b59"/>
      <path d="M0 32V70H55V32Z" fill="#152e4b"/>
      <path d="M-9 35L16 -4H81L115 35H105L80 8 57 35Z" fill="#e5f4fa"/>
      <path d="M-9 35L18 3 79 2 57 35Z" fill="#b9d5eb"/>
      <path d="M22 -2V-18H31V-2Z" fill="#223751"/>
      <path d="M20 -17H33" stroke="#dceffc" stroke-width="4"/>
      <g fill="#ffcf79"><path d="M69 42h8v14h-8zM79 42h8v14h-8zM69 29h7v6h-7zM9 44h7v11h-7zM18 44h7v11h-7zM34 44h8v11h-8z"/></g>
      <ellipse cx="78" cy="49" rx="37" ry="35" fill="url(#light)" opacity=".3"/>
    </g>
  </defs>
  <rect width="1440" height="960" fill="url(#sky)"/>
  {#each stars as p}
    <circle cx={p.x*1440} cy={p.y*535} r={.5+p.z} fill="white" opacity={p.z*.64}/>
  {/each}
  <circle cx="460" cy="269" r="218" fill="url(#halo)"/>
  <circle cx="460" cy="269" r="61" fill="#fff8e5"/>
  <path d="M0 510L170 391 286 482 352 450 414 498 561 403 594 419 707 326 779 383 804 376 964 509 1170 323 1440 447V780H0Z" fill="#6e93b4"/>
  <path d="M429 491L561 403 594 419 707 326 779 383 804 376 914 467 803 404 822 430 741 388 763 419 706 358 660 422 657 395 581 456 566 431Z" fill="#e4f0f8"/>
  <path d="M-40 354 L97 433 154 412 281 527 329 508 420 571 564 494 604 512 783 450 1132 603 1440 386V793H-40Z" fill="#466b92"/>
  <path d="M0 376L99 438 154 412 281 527 193 477 154 434 184 478 127 447 96 470Z" fill="#c6ddee"/>
  <path d="M0 464Q160 519 288 598T629 594Q781 565 1007 519L1440 604V960H0Z" fill="#33587e"/>
  {#each forest as p}
    <use href="#pine" color="#33587e" transform={`translate(${p.x*1100},${519+88*Math.sin(p.x*4)+p.y*58}) scale(${.24+p.z*.6})`}/>
  {/each}
  <path d="M0 583Q235 589 469 664Q821 536 1440 606V960H0Z" fill="url(#slope)"/>
  <path d="M0 580Q235 587 469 664Q312 633 192 632T0 649Z" fill="#d4e6f5"/>
  <g color="#193f62">
    {#each forest.slice(0,52) as p}
      <use href="#pine" transform={`translate(${p.x*920},${571+71*Math.sin(p.x*4)+p.y*40-p.z*54}) scale(${.46+p.z*.72})`}/>
    {/each}
  </g>
  <use href="#house" transform="translate(574 622) scale(.73)"/>
  <use href="#house" transform="translate(269 651) scale(1.35)"/>
  <path d="M0 666Q229 760 454 734T837 665L1440 775V960H0Z" fill="#c6deef"/>
  <path d="M375 737C588 766 480 824 667 846C436 842 563 770 375 737Z" fill="#94b9d3"/>
  <ellipse cx="378" cy="743" rx="54" ry="10" fill="url(#light)"/>
  <path d="M0 720Q198 752 383 819T886 826T1440 731V960H0Z" fill="#7296b8"/>
  <g color="#15375b">
    <use href="#pine" transform="translate(39 405) scale(4.5)"/>
    <use href="#pine" transform="translate(125 513) scale(3.2)"/>
    <use href="#pine" transform="translate(187 623) scale(2)"/>
    <use href="#pine" transform="translate(746 560) scale(3.1)"/>
    <use href="#pine" transform="translate(667 689) scale(1.85)"/>
  </g>
  <path d="M0 778Q208 785 488 899Q814 762 1079 816L1440 729V960H0Z" fill="#213f65"/>
  <path d="M0 869Q153 822 422 913T962 876T1440 884V960H0Z" fill="#122d50"/>
  {#each snow as p}
    <circle cx={p.x*1440} cy={p.y*960} r={.7+2.1*p.z} fill="white" opacity={.18+.54*p.z}/>
  {/each}
</svg>
