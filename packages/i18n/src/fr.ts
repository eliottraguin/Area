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
