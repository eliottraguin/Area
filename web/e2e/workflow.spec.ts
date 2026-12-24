import { expect, test, type Locator, type Page } from '@playwright/test'
import catalogue from '../../api/fixtures/listServices/200.json' with { type: 'json' }

// The server is simulated: it cannot save a workflow before the services are
// connected, which needs OAuth credentials.

const id = '0b8e6a52-3f1d-4a97-b2c4-9e5d7f1a6c38'

async function simulateApi(page: Page) {
  let stored: Record<string, unknown> | undefined
  let attempts = 0
  await page.route(
    (url) => url.pathname.startsWith('/api/'),
    async (route) => {
      const request = route.request()
      const call = `${request.method()} ${new URL(request.url()).pathname.slice(4)}`
      if (call === 'GET /version') {
        return route.fulfill({ json: { version: 'test', commit: '0000000' } })
      }
      if (call === 'GET /services') return route.fulfill({ json: catalogue })
      if (call === 'POST /sessions') {
        return route.fulfill({
          status: 201,
          json: {
            token: 'test-token',
            expires_at: '2099-01-01T00:00:00Z',
            account: { id, email: 'ada@example.test' },
          },
        })
      }
      if (call === 'GET /workflows') {
        const workflows = stored ? [{ id, name: stored.name, enabled: false }] : []
        return route.fulfill({ json: { workflows } })
      }
      if (call === 'POST /workflows') {
        // The first save is refused, to see the error at its step.
        if (attempts++ === 0) {
          return route.fulfill({
            status: 422,
            json: {
              title: 'Workflow validation failed',
              status: 422,
              errors: [{ code: 'too_long', field: 'title', node_id: 'then1' }],
            },
          })
        }
        stored = request.postDataJSON()
        return route.fulfill({ status: 201, json: { id, enabled: false, ...stored } })
      }
      if (call === `GET /workflows/${id}`) {
        return route.fulfill({ json: { id, enabled: false, ...stored } })
      }
      return route.fulfill({ status: 404, json: { title: 'Not found', status: 404 } })
    },
  )
}

async function press(target: Locator, key = 'Enter') {
  await target.focus()
  await target.press(key)
}

async function write(target: Locator, text: string) {
  await target.focus()
  await target.pressSequentially(text)
}

// Typing the start of an entry selects it in a closed list.
async function choose(list: Locator, entry: string) {
  // Accented letters do not reach a list as key presses: stop before the first.
  await write(list, entry.split(/[^ -~]/)[0])
  await expect(list).toHaveText(entry)
}

const languages = [
  {
    locale: 'en-US',
    repository: 'Repository',
    title: 'Title',
    channel: 'Channel',
    message: 'Message',
    subject: '{Mail subject}',
    mail: 'A mail was received',
    issue: 'Create an issue',
    post: 'Post a message',
    signIn: 'Sign in',
    email: 'Email address',
    password: 'Password',
    workflows: 'Workflows',
    create: 'Create a workflow',
    name: 'Name',
    trigger: 'Trigger',
    addCondition: 'Add a condition',
    left: 'Value to test',
    insertLeft: 'Insert a value into Value to test',
    insertSubject: 'Insert Mail subject into Value to test',
    right: 'Compared with',
    removeStep: 'Remove 1',
    add: 'Add a reaction',
    first: 'Reaction 1, if true',
    second: 'Reaction 2, if true',
    third: 'Reaction 3, if true',
    reply: 'Reply in the original Gmail conversation',
    original: 'Original mail identifier',
    originalValue: '{Mail identifier}',
    insertId: 'Insert Mail identifier into Original mail identifier',
    replyText: 'Text',
    insertLink: 'Insert Link (Reaction 1, if true) into Text',
    linkValue: '{Link (Reaction 1, if true)}',
    moveUp: 'Move 2, if true up',
    moveDown: 'Move 2, if true down',
    save: 'Save the workflow',
    tooLong: 'This value is too long.',
    edit: 'Edit Bug mails',
  },
  {
    locale: 'fr-FR',
    repository: 'Dépôt',
    title: 'Titre',
    channel: 'Canal',
    message: 'Message',
    subject: '{Objet du mail}',
    mail: 'Un mail est reçu',
    issue: 'Créer une issue',
    post: 'Publier un message',
    signIn: 'Se connecter',
    email: 'Adresse e-mail',
    password: 'Mot de passe',
    workflows: 'Workflows',
    create: 'Créer un workflow',
    name: 'Nom',
    trigger: 'Déclencheur',
    addCondition: 'Ajouter une condition',
    left: 'Valeur testée',
    insertLeft: 'Insérer une valeur dans Valeur testée',
    insertSubject: 'Insérer Objet du mail dans Valeur testée',
    right: 'Comparée à',
    removeStep: 'Retirer 1',
    add: 'Ajouter une réaction',
    first: 'Réaction 1, si vrai',
    second: 'Réaction 2, si vrai',
    third: 'Réaction 3, si vrai',
    reply: 'Répondre dans la conversation Gmail d’origine',
    original: 'Identifiant du mail d’origine',
    originalValue: '{Identifiant du mail}',
    insertId: 'Insérer Identifiant du mail dans Identifiant du mail d’origine',
    replyText: 'Texte',
    insertLink: 'Insérer Lien (Réaction 1, si vrai) dans Texte',
    linkValue: '{Lien (Réaction 1, si vrai)}',
    moveUp: 'Monter 2, si vrai',
    moveDown: 'Descendre 2, si vrai',
    save: 'Enregistrer le workflow',
    tooLong: 'Cette valeur est trop longue.',
    edit: 'Modifier Bug mails',
  },
]

for (const words of languages) {
  test.describe(words.locale, () => {
    test.use({ locale: words.locale })

    test('builds, saves and reopens a conditional workflow with the keyboard', async ({ page }) => {
      await simulateApi(page)
      const link = (name: string) => page.getByRole('link', { name, exact: true })
      const button = (name: string) => page.getByRole('button', { name, exact: true })
      const field = (name: string) => page.getByRole('textbox', { name, exact: true })
      const list = (name: string) => page.getByRole('combobox', { name, exact: true })
      const step = (name: string) => page.getByRole('group', { name, exact: true })

      async function signIn() {
        await press(page.getByRole('navigation').getByRole('link', { name: words.signIn }))
        await write(field(words.email), 'ada@example.test')
        await write(page.getByLabel(words.password), 'a-password')
        await press(page.getByRole('main').getByRole('button', { name: words.signIn }))
        await press(link(words.workflows))
      }

      await page.goto('/')
      await signIn()
      await press(link(words.create))
      await write(field(words.name), 'Bug mails')
      await choose(list(words.trigger), words.mail)

      await press(page.getByRole('checkbox', { name: words.addCondition }), 'Space')
      await press(page.locator('summary', { hasText: words.insertLeft }))
      await press(button(words.insertSubject))
      await write(field(words.right), 'bug')
      await press(button(words.removeStep))

      await choose(list(words.first), words.issue)
      await write(step(words.first).getByRole('textbox', { name: words.repository }), 'ada/triage')
      await write(step(words.first).getByRole('textbox', { name: words.title }), 'A bug')

      // The second "add" button belongs to the "if true" branch.
      await press(button(words.add).nth(1))
      await expect(list(words.second)).toBeFocused()
      await choose(list(words.second), words.post)
      await write(step(words.second).getByRole('textbox', { name: words.channel }), 'triage')
      await write(step(words.second).getByRole('textbox', { name: words.message }), 'New bug')

      // The focus follows the step that moves.
      await press(button(words.moveUp))
      await expect(button(words.moveDown)).toBeFocused()
      await press(button(words.moveDown))
      await expect(button(words.moveUp)).toBeFocused()

      await press(button(words.add).nth(1))
      await choose(list(words.third), words.reply)
      const reply = step(words.third)
      await press(reply.locator('summary', { hasText: words.original }))
      await press(button(words.insertId))
      await press(reply.locator('summary', { hasText: words.replyText }))
      await press(button(words.insertLink))

      await press(button(words.save))
      await expect(page.getByRole('alert').filter({ hasText: words.tooLong })).toBeVisible()
      const title = step(words.first).getByRole('textbox', { name: words.title })
      await expect(title).toBeFocused()
      await expect(title).toHaveValue('A bug')
      await press(button(words.save))
      await expect(link(words.edit)).toBeVisible()

      // Reload the saved workflow in the same authenticated tab.
      await page.reload()
      await press(link(words.edit))
      await expect(field(words.name)).toHaveValue('Bug mails')
      await expect(field(words.left)).toHaveValue(words.subject)
      await expect(list(words.first)).toHaveText(words.issue)
      // The other reactions are folded: open the second one.
      await press(page.getByRole('button', { name: new RegExp(`^${words.second} ·`) }))
      await expect(list(words.second)).toBeFocused()
      await expect(list(words.second)).toHaveText(words.post)
      await press(page.getByRole('button', { name: new RegExp(`^${words.third} ·`) }))
      await expect(list(words.third)).toHaveText(words.reply)
      await expect(field(words.original)).toHaveValue(words.originalValue)
      await expect(field(words.replyText)).toHaveValue(words.linkValue)
    })
  })
}
