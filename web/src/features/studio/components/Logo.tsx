
export function Logo({ size = 34 }: { size?: number }) {
  return (
    <svg
      width={size}
      height={size}
      viewBox="0 0 48 48"
      fill="none"
      aria-hidden="true"
    >
      <g transform="translate(24 26)">
        {Array.from({ length: 6 }, (_, i) => (
          <path
            key={i}
            d="M -8.45 -14.64 A 16.9 16.9 0 0 1 8.45 -14.64"
            transform={`rotate(${i * 60})`}
            stroke={i === 0 ? '#5048E5' : '#D9DDE5'}
            strokeWidth="7"
            strokeLinecap="butt"
            strokeDasharray="15 3"
            strokeDashoffset="-1"
          />
        ))}
      </g>

      <path
        d="M20 1h8l-4 6z"
        fill="#5048E5"
      />

      <path
        d="m18.5 26 3.8 3.8 7.5-8"
        stroke="#5048E5"
        strokeWidth="2.8"
        strokeLinecap="round"
        strokeLinejoin="round"
      />
    </svg>
  )
}
