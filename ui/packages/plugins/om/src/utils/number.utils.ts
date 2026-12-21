export const oneDecimal = (value: number) => Number(value.toFixed(1));

export const hours = (value: number) => `${oneDecimal(value)} h`;

export const seconds = (value: number) => `${oneDecimal(value)} s`;
