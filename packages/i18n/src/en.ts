// The reference catalog: its keys are the ones every language must provide.
export const en = {
  server: {
    loading: 'Contacting the server…',
    unreachable: 'The server cannot be reached.',
    version: 'Server {{version}}',
  },
  services: {
    title: 'Services',
    loading: 'Loading the services…',
    empty: 'No service is available.',
    actions: 'Actions',
    reactions: 'REActions',
    retry: 'Retry',
  },
  errors: {
    network: 'The server cannot be reached.',
    http: 'The server answered with an error ({{status}}).',
    invalid: 'The answer cannot be read. Check the server address.',
  },
  language: {
    label: 'Language',
  },
  nav: {
    label: 'Main navigation',
    home: 'Home',
    services: 'Services',
    register: 'Create an account',
  },
  register: {
    title: 'Create an account',
    email: 'Email address',
    password: 'Password',
    passwordHint: '8 to 128 characters.',
    submit: 'Create the account',
    submitting: 'Creating the account…',
    haveCode: 'I already have a confirmation code',
  },
  confirm: {
    title: 'Confirm your account',
    intro: 'A six-digit code was sent to {{email}}. It expires 30 minutes after it was sent. Enter it with the password chosen at registration.',
    introNoEmail: 'Enter the six-digit code received by email, with the same address and password as at registration.',
    code: 'Confirmation code',
    submit: 'Confirm the account',
    submitting: 'Confirming…',
    back: 'Back',
    done: 'Your account is confirmed.',
  },
  formErrors: {
    required: 'This field is required.',
    invalid_email: 'Enter a valid email address.',
    invalid_password: 'The password must have 8 to 128 characters.',
    invalid_confirmation: 'The code is wrong or has expired. Register again to receive a new one.',
    rejected: 'This value is rejected.',
    rateLimit: 'Too many attempts. Wait a minute, then try again.',
    busy: 'The server is busy. Try again in a moment.',
  },
  home: {
    title: 'Home',
  },
  notFound: {
    title: 'Page not found',
    text: 'This page does not exist.',
    back: 'Back to the home page',
  },
}
