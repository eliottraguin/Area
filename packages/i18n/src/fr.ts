import type { en } from './en'

// The type makes a missing or misspelled key fail the type check.
export const fr: typeof en = {
  server: {
    loading: 'Connexion au serveur…',
    unreachable: 'Le serveur est injoignable.',
    version: 'Serveur {{version}}',
  },
  services: {
    title: 'Services',
    loading: 'Chargement des services…',
    empty: 'Aucun service n’est disponible.',
    actions: 'Actions',
    reactions: 'REActions',
    retry: 'Réessayer',
  },
  subscriptions: {
    signIn: 'Connectez-vous',
    signInReason: 'pour voir les services que vous avez connectés.',
    failed: 'Les services connectés ne peuvent pas être chargés.',
    active: 'Connecté',
    notConnected: 'Non connecté',
    reconnectRequired: 'Reconnexion nécessaire.',
    reasons: {
      grant_expired: 'L’accès a expiré.',
      grant_revoked: 'L’accès a été révoqué auprès du service.',
      grant_invalid: 'L’accès n’est plus valide.',
    },
  },
  errors: {
    network: 'Le serveur est injoignable.',
    http: 'Le serveur a répondu avec une erreur ({{status}}).',
    invalid: 'La réponse est illisible. Vérifiez l’adresse du serveur.',
  },
  language: {
    label: 'Langue',
  },
  nav: {
    label: 'Navigation principale',
    home: 'Accueil',
    services: 'Services',
    login: 'Se connecter',
    register: 'Créer un compte',
  },
  register: {
    title: 'Créer un compte',
    email: 'Adresse e-mail',
    password: 'Mot de passe',
    passwordHint: '8 à 128 caractères.',
    submit: 'Créer le compte',
    submitting: 'Création du compte…',
    haveCode: 'J’ai déjà un code de confirmation',
  },
  confirm: {
    title: 'Confirmer votre compte',
    intro: 'Un code à six chiffres a été envoyé à {{email}}. Il expire 30 minutes après son envoi. Saisissez-le avec le mot de passe choisi à l’inscription.',
    introNoEmail: 'Saisissez le code à six chiffres reçu par e-mail, avec la même adresse et le même mot de passe qu’à l’inscription.',
    code: 'Code de confirmation',
    submit: 'Confirmer le compte',
    submitting: 'Confirmation…',
    back: 'Retour',
    done: 'Votre compte est confirmé.',
    signIn: 'Se connecter',
  },
  formErrors: {
    required: 'Ce champ est obligatoire.',
    invalid_email: 'Saisissez une adresse e-mail valide.',
    invalid_password: 'Le mot de passe doit comporter de 8 à 128 caractères.',
    invalid_confirmation: 'Le code est incorrect ou a expiré. Inscrivez-vous de nouveau pour en recevoir un autre.',
    rejected: 'Cette valeur est refusée.',
    rateLimit: 'Trop de tentatives. Patientez une minute, puis réessayez.',
    busy: 'Le serveur est occupé. Réessayez dans un instant.',
    credentials: 'L’adresse e-mail ou le mot de passe est incorrect, ou le compte n’est pas encore confirmé.',
  },
  login: {
    title: 'Connexion',
    email: 'Adresse e-mail',
    password: 'Mot de passe',
    submit: 'Se connecter',
    submitting: 'Connexion…',
    expired: 'Votre session a expiré. Connectez-vous de nouveau.',
    noAccount: 'Pas encore de compte ?',
  },
  session: {
    signedInAs: 'Connecté en tant que {{email}}',
    signOut: 'Se déconnecter',
  },
  home: {
    title: 'Accueil',
  },
  notFound: {
    title: 'Page introuvable',
    text: 'Cette page n’existe pas.',
    back: 'Retour à l’accueil',
  },
}
